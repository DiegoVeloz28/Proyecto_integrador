// Package apiclient implementa el cliente HTTP/HTTPS utilizado por la aplicación
// de consola (cmd/client) para consumir la API REST de SIGRIC.
package apiclient

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"app-go/internal/models"
)

// ErrConexion señala que no fue posible establecer comunicación con el servidor.
var ErrConexion = errors.New("error de conexión con el servidor")

// ErrAPI representa una respuesta HTTP de error estructurada del servidor SIGRIC.
type ErrAPI struct {
	Estado  int
	Mensaje string
}

func (e *ErrAPI) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Estado, e.Mensaje)
}

// Usuario representa una cuenta registrada devuelta por el endpoint de administración.
type Usuario struct {
	Usuario string `json:"usuario"`
	Rol     string `json:"rol"`
}

// CodigoRegistro representa un código de invitación generado por un administrador.
type CodigoRegistro struct {
	Codigo    string `json:"codigo"`
	CreadoPor string `json:"creado_por"`
	ExpiraEn  string `json:"expira_en"`
	Usado     bool   `json:"usado"`
	UsadoPor  string `json:"usado_por,omitempty"`
	Estado    string `json:"estado"`
}

// ConsultaCliente contiene el resultado público para el apartado de clientes.
type ConsultaCliente struct {
	Nombre        string `json:"nombre"`
	CodigoPaquete string `json:"codigo_paquete"`
	EstadoEntrega string `json:"estado_entrega"`
	FechaEntrega  string `json:"fecha_entrega"`
	EntregadoPor  string `json:"entregado_por"`
	TieneFoto     bool   `json:"tiene_foto"`
	URLFoto       string `json:"url_foto,omitempty"`
}

// Cliente mantiene la configuración de red y el token de sesión en memoria.
type Cliente struct {
	baseURL string
	http    *http.Client
	token   string
}

// Nuevo valida la URL del servidor y configura opcionalmente una CA personalizada para HTTPS.
func Nuevo(baseURL, caPath string, timeout time.Duration) (*Cliente, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("la dirección del servidor debe iniciar con http:// o https:// e incluir host")
	}

	transporte := &http.Transport{}
	if strings.TrimSpace(caPath) != "" {
		pemBytes, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer el certificado CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, errors.New("el archivo de certificado CA no contiene un PEM válido")
		}
		transporte.TLSClientConfig = &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		}
	}

	return &Cliente{
		baseURL: strings.TrimRight(u.String(), "/"),
		http: &http.Client{
			Timeout:   timeout,
			Transport: transporte,
		},
	}, nil
}

// Registro crea una cuenta nueva con rol usuario utilizando el código emitido por el admin.
func (c *Cliente) Registro(usuario, clave, codigoRegistro string) error {
	return c.hacer(http.MethodPost, "/registro", map[string]string{
		"usuario":         usuario,
		"clave":           clave,
		"codigo_registro": codigoRegistro,
	}, nil)
}

// Login inicia sesión y almacena el token devuelto por el servidor.
func (c *Cliente) Login(usuario, clave string) error {
	var resp struct {
		Token string `json:"token"`
	}
	if err := c.hacer(http.MethodPost, "/login", map[string]string{
		"usuario": usuario,
		"clave":   clave,
	}, &resp); err != nil {
		return err
	}
	c.token = resp.Token
	return nil
}

// CerrarSesion elimina el token guardado localmente en el cliente.
func (c *Cliente) CerrarSesion() {
	c.token = ""
}

// ConsultarEntregaCliente consulta una entrega en el apartado de clientes por nombre de foto (sin login).
func (c *Cliente) ConsultarEntregaCliente(nombreFoto string) (*ConsultaCliente, error) {
	var resp ConsultaCliente
	ruta := "/clientes/consulta?nombre=" + url.QueryEscape(nombreFoto)
	if err := c.hacer(http.MethodGet, ruta, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Listar obtiene todas las imágenes de entrega registradas.
func (c *Cliente) Listar() ([]models.Imagen, error) {
	var lista []models.Imagen
	if err := c.hacer(http.MethodGet, "/imagenes", nil, &lista); err != nil {
		return nil, err
	}
	return lista, nil
}

// Obtener consulta una imagen específica por ID.
func (c *Cliente) Obtener(id string) (*models.Imagen, error) {
	var img models.Imagen
	if err := c.hacer(http.MethodGet, "/imagenes/"+url.PathEscape(id), nil, &img); err != nil {
		return nil, err
	}
	return &img, nil
}

// Crear registra una nueva evidencia de entrega por JSON (usuario o admin).
func (c *Cliente) Crear(nombre, formato string, pesoMB float64, codigoPaquete string) (*models.Imagen, error) {
	var img models.Imagen
	cuerpo := map[string]any{
		"nombre":         nombre,
		"formato":        formato,
		"peso_mb":        pesoMB,
		"codigo_paquete": codigoPaquete,
	}
	if err := c.hacer(http.MethodPost, "/imagenes", cuerpo, &img); err != nil {
		return nil, err
	}
	return &img, nil
}

// SubirFoto envía un archivo real JPG o PNG al servidor para optimizarlo para web
// y marcar el paquete como entregado (usuario o admin). nombreFoto es opcional (ej. "Dominos 123").
func (c *Cliente) SubirFoto(rutaArchivo, codigoPaquete, nombreFoto string) (*models.Imagen, error) {
	f, err := os.Open(rutaArchivo)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir el archivo: %w", err)
	}
	defer f.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if codigoPaquete != "" {
		_ = mw.WriteField("codigo_paquete", codigoPaquete)
	}
	if nombreFoto != "" {
		_ = mw.WriteField("nombre", nombreFoto)
	}
	part, err := mw.CreateFormFile("imagen", filepath.Base(rutaArchivo))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, f); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/imagenes/subir", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConexion, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, leerErrorAPI(resp)
	}
	var img models.Imagen
	if err := json.NewDecoder(resp.Body).Decode(&img); err != nil {
		return nil, fmt.Errorf("respuesta JSON inválida del servidor: %w", err)
	}
	return &img, nil
}

// Renombrar actualiza el nombre de una imagen existente (requiere rol admin).
func (c *Cliente) Renombrar(id, nuevoNombre string) (*models.Imagen, error) {
	var img models.Imagen
	cuerpo := map[string]string{"nombre": nuevoNombre}
	if err := c.hacer(http.MethodPut, "/imagenes/"+url.PathEscape(id), cuerpo, &img); err != nil {
		return nil, err
	}
	return &img, nil
}

// Eliminar borra una imagen por ID (requiere rol admin).
func (c *Cliente) Eliminar(id string) error {
	return c.hacer(http.MethodDelete, "/imagenes/"+url.PathEscape(id), nil, nil)
}

// ListarUsuarios obtiene la lista de usuarios registrados (solo rol admin).
func (c *Cliente) ListarUsuarios() ([]Usuario, error) {
	var lista []Usuario
	if err := c.hacer(http.MethodGet, "/usuarios", nil, &lista); err != nil {
		return nil, err
	}
	return lista, nil
}

// EliminarUsuario elimina una cuenta de usuario sin borrar sus registros de entrega (solo rol admin).
func (c *Cliente) EliminarUsuario(usuario string) error {
	return c.hacer(http.MethodDelete, "/usuarios/"+url.PathEscape(usuario), nil, nil)
}

// GenerarCodigoRegistro crea un código de un solo uso para autorizar un nuevo registro (solo admin).
func (c *Cliente) GenerarCodigoRegistro() (*CodigoRegistro, error) {
	var cod CodigoRegistro
	if err := c.hacer(http.MethodPost, "/codigos-registro", nil, &cod); err != nil {
		return nil, err
	}
	return &cod, nil
}

// ListarCodigosRegistro consulta los códigos de registro emitidos (solo admin).
func (c *Cliente) ListarCodigosRegistro() ([]CodigoRegistro, error) {
	var lista []CodigoRegistro
	if err := c.hacer(http.MethodGet, "/codigos-registro", nil, &lista); err != nil {
		return nil, err
	}
	return lista, nil
}

// RevocarCodigoRegistro invalida un código de registro existente (solo admin).
func (c *Cliente) RevocarCodigoRegistro(codigo string) error {
	return c.hacer(http.MethodDelete, "/codigos-registro/"+url.PathEscape(codigo), nil, nil)
}

func (c *Cliente) hacer(metodo, ruta string, entrada any, salida any) error {
	var lector *bytes.Reader
	if entrada != nil {
		raw, err := json.Marshal(entrada)
		if err != nil {
			return err
		}
		lector = bytes.NewReader(raw)
	} else {
		lector = bytes.NewReader(nil)
	}

	req, err := http.NewRequest(metodo, c.baseURL+ruta, lector)
	if err != nil {
		return err
	}
	if entrada != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrConexion, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return leerErrorAPI(resp)
	}
	if salida != nil {
		if err := json.NewDecoder(resp.Body).Decode(salida); err != nil {
			return fmt.Errorf("respuesta JSON inválida del servidor: %w", err)
		}
	}
	return nil
}

func leerErrorAPI(resp *http.Response) error {
	var payload struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	msg := payload.Error
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &ErrAPI{Estado: resp.StatusCode, Mensaje: msg}
}
