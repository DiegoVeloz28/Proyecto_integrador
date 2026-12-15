// Package models define las entidades del dominio SIGRIC (evidencias de entrega)
// aplicando composición, encapsulamiento, validaciones y métodos con receptor de puntero.
package models

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

// EstadoEntregado refleja que la foto de evidencia confirmó la entrega del paquete.
const EstadoEntregado = "entregado"

// Metadata almacena los atributos técnicos y de optimización web de una imagen (composición).
type Metadata struct {
	PesoMB           float64 `json:"peso_mb"`
	Resolucion       string  `json:"resolucion"`
	PesoOriginalKB   float64 `json:"peso_original_kb,omitempty"`
	PesoWebKB        float64 `json:"peso_web_kb,omitempty"`
	AhorroPorcentaje float64 `json:"ahorro_porcentaje,omitempty"`
	ArchivoWeb       string  `json:"archivo_web,omitempty"`
	URLWeb           string  `json:"url_web,omitempty"`
}

// Imagen representa la fotografía de evidencia de un paquete entregado en SIGRIC.
// El campo id está encapsulado y se expone únicamente mediante ObtenerID.
type Imagen struct {
	id            string
	Nombre        string   `json:"nombre"`
	Formato       string   `json:"formato"`
	CodigoPaquete string   `json:"codigo_paquete"`
	EstadoEntrega string   `json:"estado_entrega"`
	FechaEntrega  string   `json:"fecha_entrega"`
	SubidoPor     string   `json:"subido_por,omitempty"`
	Meta          Metadata `json:"meta"`
}

// imagenJSON permite serializar y deserializar el campo privado id de forma controlada.
type imagenJSON struct {
	ID            string   `json:"id"`
	Nombre        string   `json:"nombre"`
	Formato       string   `json:"formato"`
	CodigoPaquete string   `json:"codigo_paquete"`
	EstadoEntrega string   `json:"estado_entrega"`
	FechaEntrega  string   `json:"fecha_entrega"`
	SubidoPor     string   `json:"subido_por,omitempty"`
	Meta          Metadata `json:"meta"`
}

// NuevaImagen es el constructor validado de Imagen.
// Al crearse una imagen de respaldo, el paquete queda reflejado como "entregado".
func NuevaImagen(id, nombre, formato string, pesoMB float64) (*Imagen, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("el ID de la imagen no puede estar vacío")
	}
	nombreLimpio, err := ValidarNombre(nombre)
	if err != nil {
		return nil, err
	}
	formatoLimpio, err := ValidarFormato(formato)
	if err != nil {
		return nil, err
	}
	if err := ValidarPeso(pesoMB); err != nil {
		return nil, err
	}

	return &Imagen{
		id:            id,
		Nombre:        nombreLimpio,
		Formato:       formatoLimpio,
		CodigoPaquete: codigoPaquetePorDefecto(id),
		EstadoEntrega: EstadoEntregado,
		FechaEntrega:  time.Now().UTC().Format(time.RFC3339),
		Meta: Metadata{
			PesoMB:     redondear(pesoMB, 3),
			Resolucion: estimarResolucion(pesoMB),
		},
	}, nil
}

// ObtenerID devuelve el identificador encapsulado de la imagen.
func (i *Imagen) ObtenerID() string {
	if i == nil {
		return ""
	}
	return i.id
}

// Renombrar actualiza el nombre de la imagen usando receptor de puntero tras validarlo.
func (i *Imagen) Renombrar(nuevoNombre string) error {
	nombreLimpio, err := ValidarNombre(nuevoNombre)
	if err != nil {
		return err
	}
	i.Nombre = nombreLimpio
	return nil
}

// AsignarPaquete asocia un código de paquete limpio a la evidencia de entrega.
func (i *Imagen) AsignarPaquete(codigo string) error {
	codigo = strings.TrimSpace(codigo)
	if codigo == "" {
		return nil
	}
	if len(codigo) > 40 {
		return errors.New("el código de paquete excede los 40 caracteres")
	}
	for _, r := range codigo {
		if r < 32 {
			return errors.New("el código de paquete contiene caracteres no permitidos")
		}
	}
	i.CodigoPaquete = codigo
	return nil
}

// AplicarOptimizacionWeb registra los datos reales de la imagen comprimida para servidor web.
func (i *Imagen) AplicarOptimizacionWeb(archivoWeb, urlWeb, resolucion string, originalBytes, webBytes int) {
	origKB := float64(originalBytes) / 1024.0
	webKB := float64(webBytes) / 1024.0
	ahorro := 0.0
	if originalBytes > 0 {
		ahorro = (1.0 - float64(webBytes)/float64(originalBytes)) * 100.0
	}
	i.Meta.ArchivoWeb = archivoWeb
	i.Meta.URLWeb = urlWeb
	i.Meta.Resolucion = resolucion
	i.Meta.PesoOriginalKB = redondear(origKB, 2)
	i.Meta.PesoWebKB = redondear(webKB, 2)
	i.Meta.AhorroPorcentaje = redondear(ahorro, 1)
	i.Meta.PesoMB = redondear(float64(webBytes)/(1024.0*1024.0), 4)
	if i.Meta.PesoMB <= 0 {
		i.Meta.PesoMB = 0.001
	}
}

// MarshalJSON incluye el campo encapsulado id en la representación JSON.
func (i Imagen) MarshalJSON() ([]byte, error) {
	return json.Marshal(imagenJSON{
		ID:            i.id,
		Nombre:        i.Nombre,
		Formato:       i.Formato,
		CodigoPaquete: i.CodigoPaquete,
		EstadoEntrega: i.EstadoEntrega,
		FechaEntrega:  i.FechaEntrega,
		SubidoPor:     i.SubidoPor,
		Meta:          i.Meta,
	})
}

// UnmarshalJSON restaura el campo encapsulado id desde JSON.
func (i *Imagen) UnmarshalJSON(data []byte) error {
	var aux imagenJSON
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	i.id = aux.ID
	i.Nombre = aux.Nombre
	i.Formato = aux.Formato
	i.CodigoPaquete = aux.CodigoPaquete
	i.EstadoEntrega = aux.EstadoEntrega
	i.FechaEntrega = aux.FechaEntrega
	i.SubidoPor = aux.SubidoPor
	i.Meta = aux.Meta
	return nil
}

// ValidarNombre comprueba que el nombre de archivo sea seguro y no esté vacío.
func ValidarNombre(nombre string) (string, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return "", errors.New("el nombre de la imagen es obligatorio")
	}
	if len(nombre) > 120 {
		return "", errors.New("el nombre de la imagen excede los 120 caracteres")
	}
	if strings.Contains(nombre, "..") || strings.ContainsAny(nombre, "/\\") {
		return "", errors.New("el nombre contiene caracteres de ruta no permitidos")
	}
	for _, r := range nombre {
		if r < 32 {
			return "", errors.New("el nombre contiene caracteres de control no permitidos")
		}
	}
	return nombre, nil
}

// ValidarFormato acepta únicamente formatos de imagen permitidos (jpg, jpeg, png).
func ValidarFormato(formato string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(formato))
	switch f {
	case "jpg", "jpeg", "png":
		return f, nil
	default:
		return "", errors.New("formato no permitido: use jpg, jpeg o png")
	}
}

// ValidarPeso valida que el peso en MB sea positivo y esté dentro de un límite seguro.
func ValidarPeso(pesoMB float64) error {
	if math.IsNaN(pesoMB) || math.IsInf(pesoMB, 0) {
		return errors.New("el peso debe ser un número válido")
	}
	if pesoMB <= 0 {
		return errors.New("el peso debe ser mayor a 0 MB")
	}
	if pesoMB > 500 {
		return errors.New("el peso excede el límite máximo permitido (500 MB)")
	}
	return nil
}

func codigoPaquetePorDefecto(id string) string {
	limpio := strings.TrimPrefix(id, "img-")
	if len(limpio) > 8 {
		limpio = limpio[:8]
	}
	return "PKG-" + strings.ToUpper(limpio)
}

func estimarResolucion(pesoMB float64) string {
	switch {
	case pesoMB < 1.0:
		return "1280x720"
	case pesoMB < 3.0:
		return "1920x1080"
	default:
		return "3840x2160"
	}
}

func redondear(val float64, decimales int) float64 {
	factor := math.Pow(10, float64(decimales))
	return math.Round(val*factor) / factor
}
