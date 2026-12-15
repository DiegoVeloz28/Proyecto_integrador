package auth

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func nuevoServicioPrueba(t *testing.T) *Servicio {
	t.Helper()
	t.Setenv("SIGRIC_CLAVE_ADMIN", "ClaveAdminPrueba1")
	t.Setenv("SIGRIC_CLAVE_USUARIO", "ClaveOperadorPrueba1")
	svc := Nuevo(bcrypt.MinCost, nil)
	svc.SembrarDesdeEntorno()
	return svc
}

func TestRegistroConCodigoAdminYValidaciones(t *testing.T) {
	svc := nuevoServicioPrueba(t)

	// Sin código o con código falso -> rechazado
	if err := svc.Registrar("intruso", "ClaveSegura-1", ""); !errors.Is(err, ErrCodigoRegistroInvalido) {
		t.Fatalf("registro sin código esperaba ErrCodigoRegistroInvalido, obtenido %v", err)
	}
	if err := svc.Registrar("intruso", "ClaveSegura-1", "SIG-0000-0000-0000"); !errors.Is(err, ErrCodigoRegistroInvalido) {
		t.Fatalf("registro con código falso esperaba ErrCodigoRegistroInvalido, obtenido %v", err)
	}

	// Admin genera código válido
	cod, err := svc.GenerarCodigoRegistro("admin")
	if err != nil || !strings.HasPrefix(cod.Codigo, "SIG-") {
		t.Fatalf("código generado inválido: %+v err=%v", cod, err)
	}

	// Clave corta falla con ErrClaveInvalida SIN consumir el código
	if err := svc.Registrar("luis", "corta", cod.Codigo); !errors.Is(err, ErrClaveInvalida) {
		t.Errorf("se esperaba ErrClaveInvalida, obtenido %v", err)
	}

	// Registro válido consume el código
	if err := svc.Registrar("ana", "ClaveSegura-1", cod.Codigo); err != nil {
		t.Fatalf("registro válido con código falló: %v", err)
	}

	// Reutilizar el mismo código con otro usuario -> rechazado (un solo uso)
	if err := svc.Registrar("pedro", "ClaveSegura-2", cod.Codigo); !errors.Is(err, ErrCodigoRegistroInvalido) {
		t.Errorf("reutilizar código esperaba ErrCodigoRegistroInvalido, obtenido %v", err)
	}

	// Usuario duplicado con un código nuevo -> ErrUsuarioDuplicado
	cod2, _ := svc.GenerarCodigoRegistro("admin")
	if err := svc.Registrar("ana", "ClaveSegura-1", cod2.Codigo); !errors.Is(err, ErrUsuarioDuplicado) {
		t.Errorf("se esperaba ErrUsuarioDuplicado, obtenido %v", err)
	}

	// Login y verificación de sesión + expiración
	resp, err := svc.Login("ana", "ClaveSegura-1")
	if err != nil {
		t.Fatalf("login falló: %v", err)
	}
	if len(resp.Token) != 64 || resp.Rol != "usuario" {
		t.Fatalf("login inesperado: %+v", resp)
	}
	id, err := svc.Verificar(resp.Token)
	if err != nil || id.Usuario != "ana" || id.Rol != "usuario" {
		t.Fatalf("verify falló: %+v %v", id, err)
	}

	// Simular expiración del código cod2 y del token
	futuro := time.Now().Add(DuracionCodigoRegistro + time.Minute)
	svc.ahora = func() time.Time { return futuro }
	if err := svc.Registrar("tarde", "ClaveSegura-3", cod2.Codigo); !errors.Is(err, ErrCodigoRegistroInvalido) {
		t.Errorf("código expirado esperaba ErrCodigoRegistroInvalido, obtenido %v", err)
	}
	if _, err := svc.Verificar(resp.Token); !errors.Is(err, ErrTokenInvalido) {
		t.Errorf("token expirado esperaba ErrTokenInvalido, obtenido %v", err)
	}
}

func TestRevocarCodigoRegistro(t *testing.T) {
	svc := nuevoServicioPrueba(t)
	cod, _ := svc.GenerarCodigoRegistro("admin")
	if err := svc.RevocarCodigoRegistro(cod.Codigo); err != nil {
		t.Fatalf("revocar código falló: %v", err)
	}
	if err := svc.Registrar("bloqueado", "ClaveSegura-1", cod.Codigo); !errors.Is(err, ErrCodigoRegistroInvalido) {
		t.Errorf("código revocado debía rechazarse, obtenido %v", err)
	}
}

func TestBloqueoFuerzaBruta(t *testing.T) {
	svc := nuevoServicioPrueba(t)
	for i := 0; i < MaxIntentos; i++ {
		if _, err := svc.Login("admin", "mala-clave-xx"); !errors.Is(err, ErrCredenciales) {
			t.Fatalf("intento %d: esperado ErrCredenciales, obtenido %v", i+1, err)
		}
	}
	if _, err := svc.Login("admin", "ClaveAdminPrueba1"); !errors.Is(err, ErrCuentaBloqueada) {
		t.Errorf("tras bloqueo se esperaba ErrCuentaBloqueada, obtenido %v", err)
	}
}

func TestHashBcryptConSalAleatoria(t *testing.T) {
	svc := nuevoServicioPrueba(t)
	h := string(svc.usuarios["admin"].hash)
	if !strings.HasPrefix(h, "$2a$") && !strings.HasPrefix(h, "$2b$") {
		t.Errorf("prefijo bcrypt inesperado: %s", h)
	}
	if strings.Contains(h, "ClaveAdminPrueba1") {
		t.Error("el hash nunca debe contener la clave en claro")
	}
	a, _ := HashearClave("x1234567", bcrypt.MinCost)
	b, _ := HashearClave("x1234567", bcrypt.MinCost)
	if bytes.Equal(a, b) {
		t.Error("la misma clave debe producir hashes distintos por la sal aleatoria")
	}
}

func TestListarYEliminarUsuarioRevocaSesion(t *testing.T) {
	svc := nuevoServicioPrueba(t)
	cod, _ := svc.GenerarCodigoRegistro("admin")
	if err := svc.Registrar("exempleado", "ClaveSegura-9", cod.Codigo); err != nil {
		t.Fatalf("registro falló: %v", err)
	}
	login, err := svc.Login("exempleado", "ClaveSegura-9")
	if err != nil {
		t.Fatalf("login falló: %v", err)
	}

	lista := svc.ListarUsuarios()
	encontrado := false
	for _, u := range lista {
		if u.Usuario == "exempleado" && u.Rol == "usuario" {
			encontrado = true
		}
	}
	if !encontrado {
		t.Fatalf("exempleado no apareció en ListarUsuarios: %+v", lista)
	}

	if err := svc.EliminarUsuario("exempleado"); err != nil {
		t.Fatalf("error eliminando usuario: %v", err)
	}
	if _, err := svc.Verificar(login.Token); !errors.Is(err, ErrTokenInvalido) {
		t.Errorf("el token del usuario eliminado debía quedar inválido, obtenido %v", err)
	}
	if _, err := svc.Login("exempleado", "ClaveSegura-9"); !errors.Is(err, ErrCredenciales) {
		t.Errorf("se esperaba ErrCredenciales tras eliminar usuario, obtenido %v", err)
	}
	if err := svc.EliminarUsuario("exempleado"); !errors.Is(err, ErrUsuarioNoEncontrado) {
		t.Errorf("se esperaba ErrUsuarioNoEncontrado, obtenido %v", err)
	}
}
