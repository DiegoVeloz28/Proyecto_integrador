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

// explicar traduce los errores a mensajes claros para la persona usuaria.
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
		case 503:
			fmt.Println("✗ Servicio no disponible:", e.Mensaje)
		default:
			fmt.Printf("✗ El servidor respondió %d: %s\n", e.Estado, e.Mensaje)
		}
	default:
		fmt.Println("✗ Error:", err)
	}
}

func mostrar(img *models.Imagen) {
	fmt.Printf("  ID: %s | %s | %s | %.2f MB | %s\n", img.ObtenerID(), img.Nombre, img.Formato, img.Meta.PesoMB, img.Meta.Resolucion)
}

func main() {
	servidor := flag.String("server", env("SIGRIC_SERVER", "http://localhost:8080"), "dirección del servidor (IP y puerto), ej. https://192.168.1.10:8080")
	ca := flag.String("ca", env("SIGRIC_CA", ""), "certificado PEM de confianza para HTTPS con certificado propio")
	flag.Parse()

	c, err := apiclient.Nuevo(*servidor, *ca, 5*time.Second)
	if err != nil {
		fmt.Println("Configuración inválida:", err)
		os.Exit(1)
	}
	fmt.Println("Servidor configurado:", *servidor)

	for {
		fmt.Println("\n--- SIGRIC: GESTIÓN DE IMÁGENES (CLIENTE) ---")
		fmt.Println("1. Registrarme    2. Iniciar sesión   3. Cerrar sesión")
		fmt.Println("4. Listar         5. Ver por ID       6. Registrar imagen")
		fmt.Println("7. Renombrar      8. Eliminar         0. Salir")
		switch leer("Elija una opción: ") {
		case "1":
			if err := c.Registro(leer("Usuario nuevo: "), leer("Clave (mínimo 8 caracteres): ")); err != nil {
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
			fmt.Printf("✓ %d imagen(es):\n", len(lista))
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
			nombre := leer("Nombre del archivo (ej. foto.jpg): ")
			formato := leer("Formato (jpg/png): ")
			peso, perr := strconv.ParseFloat(leer("Peso en MB (ej. 2.5): "), 64)
			if perr != nil {
				fmt.Println("✗ El peso debe ser un número.")
				break
			}
			if img, err := c.Crear(nombre, formato, peso); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Imagen registrada:")
				mostrar(img)
			}
		case "7":
			if img, err := c.Renombrar(leer("ID: "), leer("Nuevo nombre: ")); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Imagen renombrada:")
				mostrar(img)
			}
		case "8":
			if err := c.Eliminar(leer("ID: ")); err != nil {
				explicar(err)
			} else {
				fmt.Println("✓ Imagen eliminada.")
			}
		case "0":
			return
		default:
			fmt.Println("Opción no válida.")
		}
	}
}
