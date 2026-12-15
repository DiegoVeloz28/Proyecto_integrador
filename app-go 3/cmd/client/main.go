// Cliente de consola SIGRIC. Se ejecuta de forma independiente del servidor.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"app-go/internal/apiclient"
	"app-go/internal/models"
)

func env(clave, defecto string) string {
	if v := os.Getenv(clave); v != "" {
		return v
	}
	return defecto
}

var entrada = bufio.NewReader(os.Stdin)

func leer(pregunta string) string {
	fmt.Print(pregunta)
	linea, _ := entrada.ReadString('\n')
	return strings.TrimSpace(linea)
}

func explicar(err error) {
	var e *apiclient.ErrAPI
	switch {
	case errors.Is(err, apiclient.ErrConexion):
		fmt.Println("✗ No hay conexión con el servidor. Verifique que esté encendido y que la dirección sea correcta.")
	case errors.As(err, &e):
		switch e.Estado {
		case 401:
			fmt.Println("✗ No autenticado:", e.Mensaje, "(inicie sesión con la opción 2)")
		case 403:
			fmt.Println("✗ Sin permiso:", e.Mensaje)
		case 404:
			fmt.Println("✗ No encontrado:", e.Mensaje)
		case 429:
			fmt.Println("✗ Cuenta bloqueada temporalmente:", e.Mensaje)
		default:
			fmt.Printf("✗ El servidor respondió %d: %s\n", e.Estado, e.Mensaje)
		}
	default:
		fmt.Println("✗ Error:", err)
	}
}

func mostrar(img *models.Imagen) {
	extra := ""
	if img.Meta.PesoOriginalKB > 0 {
		extra = fmt.Sprintf(" | Web: %.1f KB -> %.1f KB (ahorro %.1f%%)", img.Meta.PesoOriginalKB, img.Meta.PesoWebKB, img.Meta.AhorroPorcentaje)
	}
	if img.SubidoPor != "" {
		extra += fmt.Sprintf(" | Por: %s", img.SubidoPor)
	}
	fmt.Printf("  ID: %s | Paquete: %s [%s] | %s (%s) | %.3f MB | %s%s\n",
		img.ObtenerID(), img.CodigoPaquete, strings.ToUpper(img.EstadoEntrega),
		img.Nombre, img.Formato, img.Meta.PesoMB, img.Meta.Resolucion, extra)
}

func gestionarUsuariosYCodigos(c *apiclient.Cliente) {
	for {
		usuarios, err := c.ListarUsuarios()
		if err != nil {
			explicar(err)
			return
		}
		fmt.Printf("\n--- ADMINISTRACIÓN DE USUARIOS Y CÓDIGOS (%d cuenta/s) ---\n", len(usuarios))
		for _, u := range usuarios {
			fmt.Printf("  - %-20s [%s]\n", u.Usuario, u.Rol)
		}
		fmt.Println("1. Generar código de registro (un solo uso, para autorizar un nuevo usuario)")
		fmt.Println("2. Ver / revocar códigos de registro")
		fmt.Println("3. Eliminar usuario (revoca acceso y conserva sus registros de entrega)")
		fmt.Println("0. Volver al menú principal")
		switch leer("Elija una opción: ") {
		case "1":
			cod, err := c.GenerarCodigoRegistro()
			if err != nil {
				explicar(err)
				continue
			}
			fmt.Printf("✓ Código generado: %s (expira: %s)\n", cod.Codigo, cod.ExpiraEn)
			fmt.Println("  Envíe este código al nuevo usuario para que pueda registrarse.")
		case "2":
			codigos, err := c.ListarCodigosRegistro()
			if err != nil {
				explicar(err)
				continue
			}
			if len(codigos) == 0 {
				fmt.Println("No hay códigos de registro generados todavía.")
				continue
			}
			for _, cd := range codigos {
				extra := ""
				if cd.UsadoPor != "" {
					extra = " (usado por " + cd.UsadoPor + ")"
				}
				fmt.Printf("  - %s | %s%s | expira: %s\n", cd.Codigo, strings.ToUpper(cd.Estado), extra, cd.ExpiraEn)
			}
			rev := leer("Si desea revocar un código, escríbalo (o Enter para continuar): ")
			if rev != "" {
				if err := c.RevocarCodigoRegistro(rev); err != nil {
					explicar(err)
				} else {
					fmt.Println("✓ Código revocado.")
				}
			}
		case "3":
			objetivo := leer("Nombre de usuario a eliminar: ")
			if objetivo == "" {
				fmt.Println("Operación cancelada.")
				continue
			}
			confirmar := strings.ToLower(leer(fmt.Sprintf("¿Eliminar cuenta '%s' (sus entregas se conservarán)? (s/n): ", objetivo)))
			if confirmar != "s" && confirmar != "si" && confirmar != "sí" {
				fmt.Println("Operación cancelada.")
				continue
			}
			if err := c.EliminarUsuario(objetivo); err != nil {
				explicar(err)
			} else {
				fmt.Printf("✓ Usuario '%s' eliminado. Sus registros de entrega se conservan intactos.\n", objetivo)
			}
		case "0", "":
			return
		default:
			fmt.Println("Opción no válida.")
		}
	}
}

func main() {
	servidor := flag.String("server", env("SIGRIC_SERVER", "http://localhost:8080"), "dirección del servidor (IP y puerto), ej. https://192.168.1.10:8080")
	ca := flag.String("ca", env("SIGRIC_CA", ""), "certificado PEM de confianza para HTTPS con certificado propio")
	flag.Parse()

	c, err := apiclient.Nuevo(*servidor, *ca, 10*time.Second)
	if err != nil {
		fmt.Println("Configuración inválida:", err)
		os.Exit(1)
	}
	fmt.Println("Servidor configurado:", *servidor)

	for {
		fmt.Println("\n--- SIGRIC: EVIDENCIAS DE ENTREGA (CLIENTE) ---")
		fmt.Println("1. Registrarme (con código)   2. Iniciar sesión        3. Cerrar sesión")
		fmt.Println("4. Listar entregas            5. Ver por ID            6. Registrar entrega (metadatos)")
		fmt.Println("7. Subir foto real (optimiza JPG/PNG para web)         8. Renombrar   9. Eliminar entrega")
		fmt.Println("10. Usuarios y códigos (admin)                         11. Apartado Clientes (consultar entrega)")
		fmt.Println("0. Salir")
		switch leer("Elija una opción: ") {
		case "1":
			usuario := leer("Usuario nuevo: ")
			clave := leer("Clave (mínimo 8 caracteres): ")
			codigo := leer("Código de registro (solicitado al administrador): ")
			if err := c.Registro(usuario, clave, codigo); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Usuario registrado. Ahora inicie sesión.")
			}
		case "2":
			if err := c.Login(leer("Usuario: "), leer("Clave: ")); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Sesión iniciada.")
			}
		case "3":
			c.CerrarSesion()
			fmt.Println("✓ Sesión cerrada.")
		case "4":
			lista, err := c.Listar()
			if err != nil {
				explicar(err)
				break
			}
			fmt.Printf("✓ %d entrega(s) registrada(s):\n", len(lista))
			for i := range lista {
				mostrar(&lista[i])
			}
		case "5":
			if img, err := c.Obtener(leer("ID: ")); err != nil {
				explicar(err)
			} else {
				mostrar(img)
			}
		case "6":
			paquete := leer("Código de paquete (opcional, ej. PKG-001): ")
			nombre := leer("Nombre de la foto (ej. Dominos 123.jpg): ")
			formato := leer("Formato (jpg/png): ")
			peso, perr := strconv.ParseFloat(leer("Peso en MB (ej. 2.5): "), 64)
			if perr != nil {
				fmt.Println("✗ El peso debe ser un número.")
				break
			}
			if img, err := c.Crear(nombre, formato, peso, paquete); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Paquete marcado como ENTREGADO:")
				mostrar(img)
			}
		case "7":
			ruta := leer("Ruta local de la foto (.jpg o .png): ")
			nombre := leer("Nombre para buscar la foto (opcional, ej. Dominos 123): ")
			paquete := leer("Código de paquete (opcional, ej. PKG-001): ")
			if img, err := c.SubirFoto(ruta, paquete, nombre); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Foto optimizada para web y paquete marcado como ENTREGADO:")
				mostrar(img)
			}
		case "8":
			if img, err := c.Renombrar(leer("ID: "), leer("Nuevo nombre: ")); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Imagen renombrada:")
				mostrar(img)
			}
		case "9":
			if err := c.Eliminar(leer("ID: ")); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Evidencia eliminada.")
			}
		case "10":
			gestionarUsuariosYCodigos(c)
		case "11":
			nombre := leer("Nombre de la foto de entrega (ej. Dominos 123): ")
			resp, err := c.ConsultarEntregaCliente(nombre)
			if err != nil {
				explicar(err)
				break
			}
			fmt.Println("✓ Entrega encontrada:")
			fmt.Printf("  Paquete:       %s [%s]\n", resp.CodigoPaquete, strings.ToUpper(resp.EstadoEntrega))
			fmt.Printf("  Foto:          %s\n", resp.Nombre)
			fmt.Printf("  Entregado por: %s\n", resp.EntregadoPor)
			fmt.Printf("  Fecha:         %s\n", resp.FechaEntrega)
			if resp.TieneFoto {
				fmt.Printf("  Ver foto web:  %s%s\n", strings.TrimRight(*servidor, "/"), resp.URLFoto)
			}
		case "0":
			return
		default:
			fmt.Println("Opción no válida.")
		}
	}
}
