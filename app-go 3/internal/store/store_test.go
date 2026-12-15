package store

import (
	"errors"
	"path/filepath"
	"testing"

	"app-go/internal/models"
)

func TestMemoriaCRUD(t *testing.T) {
	repo := NuevaMemoria()
	img, err := models.NuevaImagen("img-1", "foto.jpg", "jpg", 2.0)
	if err != nil {
		t.Fatalf("error creando modelo: %v", err)
	}

	if err := repo.Crear(*img); err != nil {
		t.Fatalf("error al crear: %v", err)
	}
	if len(repo.Listar()) != 1 {
		t.Fatalf("esperaba 1 imagen, obtuve %d", len(repo.Listar()))
	}

	obtenida, err := repo.Obtener("img-1")
	if err != nil || obtenida.Nombre != "foto.jpg" {
		t.Fatalf("error obteniendo imagen: %v, %+v", err, obtenida)
	}

	if err := obtenida.Renombrar("nueva.jpg"); err != nil {
		t.Fatalf("error renombrando: %v", err)
	}
	if err := repo.Actualizar(*obtenida); err != nil {
		t.Fatalf("error actualizando: %v", err)
	}

	actualizada, _ := repo.Obtener("img-1")
	if actualizada.Nombre != "nueva.jpg" {
		t.Errorf("nombre esperado nueva.jpg, obtenido %s", actualizada.Nombre)
	}

	if err := repo.Eliminar("img-1"); err != nil {
		t.Fatalf("error eliminando: %v", err)
	}
	if _, err := repo.Obtener("img-1"); !errors.Is(err, ErrNoEncontrado) {
		t.Errorf("se esperaba ErrNoEncontrado, se obtuvo %v", err)
	}
}

func TestArchivoPersistencia(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "datos.json")
	repo1, err := NuevoArchivo(ruta)
	if err != nil {
		t.Fatalf("error abriendo archivo: %v", err)
	}

	img, _ := models.NuevaImagen("img-persist", "reporte.png", "png", 4.2)
	if err := repo1.Crear(*img); err != nil {
		t.Fatalf("error guardando en archivo: %v", err)
	}

	repo2, err := NuevoArchivo(ruta)
	if err != nil {
		t.Fatalf("error recargando archivo: %v", err)
	}
	recuperada, err := repo2.Obtener("img-persist")
	if err != nil {
		t.Fatalf("no se encontró imagen persistida: %v", err)
	}
	if recuperada.Nombre != "reporte.png" || recuperada.EstadoEntrega != models.EstadoEntregado {
		t.Errorf("datos persistidos inesperados: %+v", recuperada)
	}
}

func TestBuscarParaClientePorNombreSinExtensionYNoEnumera(t *testing.T) {
	repo := NuevaMemoria()
	img, _ := models.NuevaImagen("img-dom", "Dominos 123.jpg", "jpg", 1.1)
	img.SubidoPor = "repartidor_juan"
	_ = img.AsignarPaquete("DOM-123")
	_ = repo.Crear(*img)

	// Coincidencia exacta sin extensión e insensible a mayúsculas
	encontrada, err := repo.BuscarParaCliente("dominos 123")
	if err != nil || encontrada.SubidoPor != "repartidor_juan" {
		t.Fatalf("debía encontrar Dominos 123.jpg: %+v err=%v", encontrada, err)
	}
	// Coincidencia con extensión completa
	if _, err := repo.BuscarParaCliente("Dominos 123.jpg"); err != nil {
		t.Errorf("debía encontrar con extensión: %v", err)
	}
	// Coincidencia parcial debe fallar para evitar enumeración
	if _, err := repo.BuscarParaCliente("Dominos"); !errors.Is(err, ErrNoEncontrado) {
		t.Errorf("búsqueda parcial debía devolver ErrNoEncontrado, obtenido %v", err)
	}
}
