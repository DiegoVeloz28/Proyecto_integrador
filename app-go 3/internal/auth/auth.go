// Package auth implementa la autenticación de SIGRIC en Go:
//   - Registro controlado mediante códigos de un solo uso emitidos por el administrador (siempre rol "usuario").
//   - Hash de contraseñas con bcrypt (costo 12 por defecto, sal aleatoria por clave).
//   - Mitigación contra enumeración de usuarios (hash ficticio en tiempo comparable).
//   - Tokens criptográficos aleatorios de 256 bits con expiración de 15 minutos.
//   - Bloqueo temporal (60 s) tras 5 intentos fallidos de inicio de sesión.
//   - Administración de usuarios (listar y eliminar cuentas con revocación inmediata de sesiones).
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	CostoBcryptPorDefecto  = 12
	DuracionSesion         = 15 * time.Minute
	DuracionCodigoRegistro = 30 * time.Minute
	MaxIntentos            = 5
	DuracionBloqueo        = 60 * time.Second
)

var (
	ErrUsuarioInvalido        = errors.New("usuario inválido (3-32 caracteres: letras, números, _, ., -)")
	ErrClaveInvalida          = errors.New("la clave debe tener entre 8 y 72 caracteres")
	ErrUsuarioDuplicado       = errors.New("el usuario ya existe")
	ErrUsuarioNoEncontrado    = errors.New("usuario no encontrado")
	ErrCredenciales           = errors.New("credenciales inválidas")
	ErrCuentaBloqueada        = errors.New("cuenta bloqueada temporalmente por intentos fallidos")
	ErrTokenInvalido          = errors.New("token inválido o expirado")
	ErrCodigoRegistroInvalido = errors.New("código de registro inválido, ya utilizado o expirado; solicite uno al administrador")
	ErrCodigoNoEncontrado     = errors.New("código de registro no encontrado")
)

var regexUsuario = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// RespLogin representa el resultado de un inicio de sesión exitoso.
type RespLogin struct {
	Token    string `json:"token"`
	Usuario  string `json:"usuario"`
	Rol      string `json:"rol"`
	ExpiraEn int    `json:"expira_en"`
}

// Identidad identifica al usuario autenticado a partir de su token.
type Identidad struct {
	Usuario string `json:"usuario"`
	Rol     string `json:"rol"`
}

// InfoUsuario expone los datos públicos de una cuenta para administración (sin hash).
type InfoUsuario struct {
	Usuario string `json:"usuario"`
	Rol     string `json:"rol"`
}

// CodigoRegistro representa un código de invitación de un solo uso generado por el admin.
type CodigoRegistro struct {
	Codigo    string `json:"codigo"`
	CreadoPor string `json:"creado_por"`
	ExpiraEn  string `json:"expira_en"`
	Usado     bool   `json:"usado"`
	UsadoPor  string `json:"usado_por,omitempty"`
	Estado    string `json:"estado"`
}

type usuario struct {
	hash []byte
	rol  string
}

type sesion struct {
	usuario string
	rol     string
	expira  time.Time
}

type estadoIntentos struct {
	fallos         int
	bloqueadoHasta time.Time
}

type codigoInvitacion struct {
	codigo    string
	creadoPor string
	expira    time.Time
	usado     bool
	usadoPor  string
}

// Servicio administra usuarios, códigos de registro, sesiones y bloqueo por fuerza bruta en memoria.
type Servicio struct {
	costo        int
	hashFicticio []byte
	log          *log.Logger
	ahora        func() time.Time

	mu       sync.Mutex
	usuarios map[string]usuario
	sesiones map[string]sesion
	intentos map[string]*estadoIntentos
	codigos  map[string]*codigoInvitacion
}

// HashearClave genera un hash bcrypt con sal aleatoria.
func HashearClave(clave string, costo int) ([]byte, error) {
	if len(clave) < 8 || len(clave) > 72 {
		return nil, ErrClaveInvalida
	}
	if costo < bcrypt.MinCost || costo > bcrypt.MaxCost {
		costo = CostoBcryptPorDefecto
	}
	return bcrypt.GenerateFromPassword([]byte(clave), costo)
}

// VerificarClave valida una contraseña en claro contra un hash bcrypt.
func VerificarClave(clave string, hash []byte) bool {
	return bcrypt.CompareHashAndPassword(hash, []byte(clave)) == nil
}

// Nuevo inicializa el servicio de autenticación con el costo bcrypt indicado.
func Nuevo(costo int, logger *log.Logger) *Servicio {
	if costo < bcrypt.MinCost || costo > bcrypt.MaxCost {
		costo = CostoBcryptPorDefecto
	}
	hashFicticio, err := bcrypt.GenerateFromPassword([]byte("ficticio-no-valido"), costo)
	if err != nil {
		panic("no se pudo generar hash ficticio inicial: " + err.Error())
	}
	return &Servicio{
		costo:        costo,
		hashFicticio: hashFicticio,
		log:          logger,
		ahora:        time.Now,
		usuarios:     make(map[string]usuario),
		sesiones:     make(map[string]sesion),
		intentos:     make(map[string]*estadoIntentos),
		codigos:      make(map[string]*codigoInvitacion),
	}
}

// Costo devuelve el costo bcrypt configurado.
func (s *Servicio) Costo() int {
	return s.costo
}

// SembrarDesdeEntorno crea las cuentas iniciales admin y operador desde variables de entorno.
func (s *Servicio) SembrarDesdeEntorno() {
	semillas := []struct {
		nombre   string
		variable string
		rol      string
	}{
		{"admin", "SIGRIC_CLAVE_ADMIN", "admin"},
		{"operador", "SIGRIC_CLAVE_USUARIO", "usuario"},
	}
	for _, item := range semillas {
		clave := os.Getenv(item.variable)
		if len(clave) >= 8 && len(clave) <= 72 {
			if err := s.crearUsuarioConRol(item.nombre, clave, item.rol); err == nil {
				s.logf("USUARIO_SEMBRADO usuario=%s rol=%s", item.nombre, item.rol)
			}
		} else {
			s.logf("ADVERTENCIA variable %s no definida o menor a 8 caracteres: %s no se crea", item.variable, item.nombre)
		}
	}
}

// GenerarCodigoRegistro crea un código criptográfico aleatorio de un solo uso válido por 30 minutos.
func (s *Servicio) GenerarCodigoRegistro(creadoPor string) (*CodigoRegistro, error) {
	codigo, err := generarCodigoInvitacion()
	if err != nil {
		return nil, err
	}
	expira := s.ahora().Add(DuracionCodigoRegistro)

	s.mu.Lock()
	s.codigos[codigo] = &codigoInvitacion{
		codigo:    codigo,
		creadoPor: creadoPor,
		expira:    expira,
	}
	s.mu.Unlock()

	s.logf("CODIGO_REGISTRO_GENERADO codigo=%s creado_por=%s", codigo, creadoPor)
	return &CodigoRegistro{
		Codigo:    codigo,
		CreadoPor: creadoPor,
		ExpiraEn:  expira.UTC().Format(time.RFC3339),
		Usado:     false,
		Estado:    "activo",
	}, nil
}

// ListarCodigosRegistro devuelve el historial de códigos generados y su estado actual.
func (s *Servicio) ListarCodigosRegistro() []CodigoRegistro {
	ahora := s.ahora()
	s.mu.Lock()
	defer s.mu.Unlock()

	lista := make([]CodigoRegistro, 0, len(s.codigos))
	for _, c := range s.codigos {
		estado := "activo"
		if c.usado {
			estado = "usado"
		} else if ahora.After(c.expira) {
			estado = "expirado"
		}
		lista = append(lista, CodigoRegistro{
			Codigo:    c.codigo,
			CreadoPor: c.creadoPor,
			ExpiraEn:  c.expira.UTC().Format(time.RFC3339),
			Usado:     c.usado,
			UsadoPor:  c.usadoPor,
			Estado:    estado,
		})
	}
	sort.Slice(lista, func(i, j int) bool {
		if lista[i].Estado != lista[j].Estado {
			return prioridadEstado(lista[i].Estado) < prioridadEstado(lista[j].Estado)
		}
		return lista[i].Codigo < lista[j].Codigo
	})
	return lista
}

func prioridadEstado(estado string) int {
	switch estado {
	case "activo":
		return 0
	case "usado":
		return 1
	default:
		return 2
	}
}

// RevocarCodigoRegistro invalida un código de registro existente para que ya no pueda usarse.
func (s *Servicio) RevocarCodigoRegistro(codigo string) error {
	cod := normalizarCodigo(codigo)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.codigos[cod]; !ok {
		return ErrCodigoNoEncontrado
	}
	delete(s.codigos, cod)
	s.logf("CODIGO_REGISTRO_REVOCADO codigo=%s", cod)
	return nil
}

// Registrar crea una cuenta nueva con rol "usuario" exigiendo un código de registro válido
// emitido por el administrador. Los errores de formato o usuario duplicado no consumen el código.
func (s *Servicio) Registrar(nombre, clave, codigoRegistro string) error {
	if !regexUsuario.MatchString(nombre) {
		return ErrUsuarioInvalido
	}
	if len(clave) < 8 || len(clave) > 72 {
		return ErrClaveInvalida
	}

	cod := normalizarCodigo(codigoRegistro)
	if cod == "" {
		s.logf("REGISTRO_RECHAZADO usuario=%s motivo=codigo_ausente", nombre)
		return ErrCodigoRegistroInvalido
	}

	// Prevalidación antes del hashing para evitar gastar CPU en solicitudes inválidas.
	s.mu.Lock()
	if _, existe := s.usuarios[nombre]; existe {
		s.mu.Unlock()
		s.logf("REGISTRO_RECHAZADO usuario=%s motivo=ya_existe", nombre)
		return ErrUsuarioDuplicado
	}
	inv, ok := s.codigos[cod]
	if !ok || inv.usado || s.ahora().After(inv.expira) {
		s.mu.Unlock()
		s.logf("REGISTRO_RECHAZADO usuario=%s motivo=codigo_invalido", nombre)
		return ErrCodigoRegistroInvalido
	}
	s.mu.Unlock()

	hash, err := HashearClave(clave, s.costo)
	if err != nil {
		return err
	}

	// Revalidación atómica bajo mutex (evita reutilizar el mismo código en peticiones concurrentes).
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, existe := s.usuarios[nombre]; existe {
		s.logf("REGISTRO_RECHAZADO usuario=%s motivo=ya_existe", nombre)
		return ErrUsuarioDuplicado
	}
	inv, ok = s.codigos[cod]
	if !ok || inv.usado || s.ahora().After(inv.expira) {
		s.logf("REGISTRO_RECHAZADO usuario=%s motivo=codigo_invalido", nombre)
		return ErrCodigoRegistroInvalido
	}

	s.usuarios[nombre] = usuario{hash: hash, rol: "usuario"}
	inv.usado = true
	inv.usadoPor = nombre
	s.logf("REGISTRO_OK usuario=%s rol=usuario codigo=%s", nombre, cod)
	return nil
}

func (s *Servicio) crearUsuarioConRol(nombre, clave, rol string) error {
	hash, err := HashearClave(clave, s.costo)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, existe := s.usuarios[nombre]; existe {
		return ErrUsuarioDuplicado
	}
	s.usuarios[nombre] = usuario{hash: hash, rol: rol}
	return nil
}

// Login verifica credenciales, aplica bloqueo por fuerza bruta y emite un token de sesión.
func (s *Servicio) Login(nombre, clave string) (*RespLogin, error) {
	if len(nombre) > 32 || len(clave) > 72 {
		return nil, ErrCredenciales
	}

	ahora := s.ahora()
	s.mu.Lock()
	est, ok := s.intentos[nombre]
	if !ok {
		est = &estadoIntentos{}
		s.intentos[nombre] = est
	}
	if ahora.Before(est.bloqueadoHasta) {
		s.mu.Unlock()
		s.logf("LOGIN_BLOQUEADO usuario=%s", nombre)
		return nil, ErrCuentaBloqueada
	}
	u, existe := s.usuarios[nombre]
	hashObjetivo := s.hashFicticio
	if existe {
		hashObjetivo = u.hash
	}
	s.mu.Unlock()

	// Verificación bcrypt fuera del mutex y siempre ejecutada para mitigar ataques de tiempo.
	valido := VerificarClave(clave, hashObjetivo) && existe

	s.mu.Lock()
	defer s.mu.Unlock()
	if !valido {
		est.fallos++
		if est.fallos >= MaxIntentos {
			est.bloqueadoHasta = s.ahora().Add(DuracionBloqueo)
			est.fallos = 0
		}
		s.logf("LOGIN_FALLIDO usuario=%s", nombre)
		return nil, ErrCredenciales
	}

	token, err := generarToken()
	if err != nil {
		return nil, err
	}
	est.fallos = 0
	s.sesiones[token] = sesion{
		usuario: nombre,
		rol:     u.rol,
		expira:  s.ahora().Add(DuracionSesion),
	}

	s.logf("LOGIN_OK usuario=%s rol=%s", nombre, u.rol)
	return &RespLogin{
		Token:    token,
		Usuario:  nombre,
		Rol:      u.rol,
		ExpiraEn: int(DuracionSesion.Seconds()),
	}, nil
}

// Verificar valida un token de sesión activo y devuelve su identidad.
func (s *Servicio) Verificar(token string) (*Identidad, error) {
	if token == "" {
		return nil, ErrTokenInvalido
	}
	s.mu.Lock()
	ses, ok := s.sesiones[token]
	if !ok || s.ahora().After(ses.expira) {
		delete(s.sesiones, token)
		s.mu.Unlock()
		s.logf("VERIFY_FALLIDO motivo=token_invalido_o_expirado")
		return nil, ErrTokenInvalido
	}
	s.mu.Unlock()
	return &Identidad{
		Usuario: ses.usuario,
		Rol:     ses.rol,
	}, nil
}

// ListarUsuarios devuelve todas las cuentas registradas ordenadas alfabéticamente (sin contraseñas).
func (s *Servicio) ListarUsuarios() []InfoUsuario {
	s.mu.Lock()
	defer s.mu.Unlock()

	lista := make([]InfoUsuario, 0, len(s.usuarios))
	for nombre, u := range s.usuarios {
		lista = append(lista, InfoUsuario{
			Usuario: nombre,
			Rol:     u.rol,
		})
	}
	sort.Slice(lista, func(i, j int) bool {
		return lista[i].Usuario < lista[j].Usuario
	})
	return lista
}

// EliminarUsuario borra una cuenta del sistema y revoca de inmediato todas sus sesiones activas.
// No afecta los registros históricos de entregas creados por ese usuario.
func (s *Servicio) EliminarUsuario(nombre string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, existe := s.usuarios[nombre]; !existe {
		return ErrUsuarioNoEncontrado
	}
	delete(s.usuarios, nombre)
	delete(s.intentos, nombre)
	for tok, ses := range s.sesiones {
		if ses.usuario == nombre {
			delete(s.sesiones, tok)
		}
	}
	s.logf("USUARIO_ELIMINADO usuario=%s", nombre)
	return nil
}

func generarToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func generarCodigoInvitacion() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	h := strings.ToUpper(hex.EncodeToString(buf))
	return fmt.Sprintf("SIG-%s-%s-%s", h[0:4], h[4:8], h[8:12]), nil
}

func normalizarCodigo(codigo string) string {
	return strings.ToUpper(strings.TrimSpace(codigo))
}

func (s *Servicio) logf(formato string, args ...any) {
	if s.log != nil {
		s.log.Printf("[AUTH] "+formato, args...)
	}
}
