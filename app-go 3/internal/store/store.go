// Package store implementa la persistencia de imágenes mediante una interfaz
// Repositorio con implementación en memoria y en archivo JSON por composición.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"app-go/internal/models"
)

// ErrNoEncontrado se devuelve cuando el ID solicitado no existe en el repositorio.
var ErrNoEncontrado = errors.New("imagen no encontrada")

// Repositorio define el contrato de almacenamiento para evidencias de entrega.
type Repositorio interface {
	Listar() []models.Imagen
	Obtener(id string) (*models.Imagen, error)
	BuscarParaCliente(consulta string) (*models.Imagen, error)
	Crear(img models.Imagen) error
	Actualizar(img models.Imagen) error
	Eliminar(id string) error
}

// Memoria almacena las imágenes en RAM de forma segura para acceso concurrente.
type Memoria struct {
	mu   sync.RWMutex
	data map[string]models.Imagen
}

// NuevaMemoria crea un repositorio vacío en memoria.
func NuevaMemoria() *Memoria {
	return &Memoria{
		data: make(map[string]models.Imagen),
	}
}

// Listar devuelve todas las imágenes ordenadas por ID.
func (m *Memoria) Listar() []models.Imagen {
	m.mu.RLock()
	defer m.mu.RUnlock()

	lista := make([]models.Imagen, 0, len(m.data))
	for _, img := range m.data {
		lista = append(lista, img)
	}
	sort.Slice(lista, func(i, j int) bool {
		return lista[i].ObtenerID() < lista[j].ObtenerID()
	})
	return lista
}

// Obtener busca una imagen por su identificador.
func (m *Memoria) Obtener(id string) (*models.Imagen, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	img, ok := m.data[id]
	if !ok {
		return nil, ErrNoEncontrado
	}
	copia := img
	return &copia, nil
}

// BuscarParaCliente busca una entrega por coincidencia exacta (insensible a mayúsculas)
// del nombre de la foto (con o sin extensión .jpg/.jpeg/.png) o del código de paquete.
// No admite coincidencias parciales para evitar que un cliente enumere paquetes de terceros.
func (m *Memoria) BuscarParaCliente(consulta string) (*models.Imagen, error) {
	q := strings.ToLower(strings.TrimSpace(consulta))
	if q == "" {
		return nil, ErrNoEncontrado
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	var mejor *models.Imagen
	for _, img := range m.data {
		nombreComp := strings.ToLower(strings.TrimSpace(img.Nombre))
		ext := strings.ToLower(filepath.Ext(nombreComp))
		nombreSinExt := strings.TrimSuffix(nombreComp, ext)
		codigo := strings.ToLower(strings.TrimSpace(img.CodigoPaquete))

		if q == nombreComp || q == nombreSinExt || (codigo != "" && q == codigo) {
			copia := img
			if mejor == nil || copia.FechaEntrega > mejor.FechaEntrega {
				mejor = &copia
			}
		}
	}
	if mejor == nil {
		return nil, ErrNoEncontrado
	}
	return mejor, nil
}

// Crear inserta una nueva imagen en memoria.
func (m *Memoria) Crear(img models.Imagen) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data[img.ObtenerID()] = img
	return nil
}

// Actualizar modifica una imagen existente o devuelve ErrNoEncontrado.
func (m *Memoria) Actualizar(img models.Imagen) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := img.ObtenerID()
	if _, ok := m.data[id]; !ok {
		return ErrNoEncontrado
	}
	m.data[id] = img
	return nil
}

// Eliminar borra una imagen existente o devuelve ErrNoEncontrado.
func (m *Memoria) Eliminar(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.data[id]; !ok {
		return ErrNoEncontrado
	}
	delete(m.data, id)
	return nil
}

// Archivo extiende Memoria mediante composición para persistir cambios en disco (JSON).
type Archivo struct {
	*Memoria
	ruta      string
	muArchivo sync.Mutex
}

// NuevoArchivo abre o prepara un archivo JSON de persistencia y carga registros previos.
func NuevoArchivo(ruta string) (*Archivo, error) {
	a := &Archivo{
		Memoria: NuevaMemoria(),
		ruta:    ruta,
	}

	raw, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return a, nil
		}
		return nil, err
	}
	if len(raw) == 0 {
		return a, nil
	}

	var cargadas []models.Imagen
	if err := json.Unmarshal(raw, &cargadas); err != nil {
		return nil, err
	}
	for _, img := range cargadas {
		_ = a.Memoria.Crear(img)
	}
	return a, nil
}

// Crear guarda la imagen en memoria y persiste el archivo JSON.
func (a *Archivo) Crear(img models.Imagen) error {
	a.muArchivo.Lock()
	defer a.muArchivo.Unlock()

	if err := a.Memoria.Crear(img); err != nil {
		return err
	}
	return a.guardar()
}

// Actualizar actualiza la imagen en memoria y persiste el archivo JSON.
func (a *Archivo) Actualizar(img models.Imagen) error {
	a.muArchivo.Lock()
	defer a.muArchivo.Unlock()

	if err := a.Memoria.Actualizar(img); err != nil {
		return err
	}
	return a.guardar()
}

// Eliminar borra la imagen en memoria y persiste el archivo JSON.
func (a *Archivo) Eliminar(id string) error {
	a.muArchivo.Lock()
	defer a.muArchivo.Unlock()

	if err := a.Memoria.Eliminar(id); err != nil {
		return err
	}
	return a.guardar()
}

func (a *Archivo) guardar() error {
	dir := filepath.Dir(a.ruta)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(a.Memoria.Listar(), "", "  ")
	if err != nil {
		return err
	}
	tmp := a.ruta + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.ruta)
}
