package models

import (
	"encoding/json"
	"testing"
)

func TestNuevaImagenValidaYEstadoEntregado(t *testing.T) {
	img, err := NuevaImagen("img-01", "entrega.jpg", "JPG", 2.5)
	if err != nil {
		t.Fatalf("no se esperaba error, se obtuvo: %v", err)
	}
	if img.ObtenerID() != "img-01" {
		t.Errorf("ID esperado img-01, obtenido %s", img.ObtenerID())
	}
	if img.Formato != "jpg" {
		t.Errorf("formato esperado jpg, obtenido %s", img.Formato)
	}
	if img.EstadoEntrega != EstadoEntregado {
		t.Errorf("estado esperado %s, obtenido %s", EstadoEntregado, img.EstadoEntrega)
	}
	if img.CodigoPaquete == "" || img.FechaEntrega == "" {
		t.Errorf("se esperaban código de paquete y fecha de entrega: %+v", img)
	}
}

func TestNuevaImagenValidaciones(t *testing.T) {
	casos := []struct {
		desc    string
		id      string
		nombre  string
		formato string
		peso    float64
	}{
		{"id vacío", "", "a.jpg", "jpg", 1.0},
		{"nombre vacío", "1", "   ", "jpg", 1.0},
		{"path traversal", "1", "../secreto.jpg", "jpg", 1.0},
		{"formato pdf no permitido", "1", "doc.pdf", "pdf", 1.0},
		{"peso negativo", "1", "a.png", "png", -3.0},
		{"peso cero", "1", "a.png", "png", 0},
		{"peso excesivo", "1", "a.png", "png", 600},
	}

	for _, c := range casos {
		t.Run(c.desc, func(t *testing.T) {
			if _, err := NuevaImagen(c.id, c.nombre, c.formato, c.peso); err == nil {
				t.Errorf("se esperaba error en caso %q", c.desc)
			}
		})
	}
}

func TestRenombrarYOptimizacionConPuntero(t *testing.T) {
	img, err := NuevaImagen("img-02", "original.png", "png", 1.2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if err := img.Renombrar("renombrada.png"); err != nil {
		t.Fatalf("no se pudo renombrar: %v", err)
	}
	if err := img.AsignarPaquete("ENT-2026-88"); err != nil {
		t.Fatalf("no se pudo asignar paquete: %v", err)
	}
	img.AplicarOptimizacionWeb("img-02.jpg", "/web/imagenes/img-02.jpg", "1280x720", 1000000, 150000)

	if img.Nombre != "renombrada.png" || img.CodigoPaquete != "ENT-2026-88" {
		t.Errorf("actualización con puntero fallida: %+v", img)
	}
	if img.Meta.AhorroPorcentaje != 85.0 {
		t.Errorf("ahorro esperado 85.0%%, obtenido %.1f%%", img.Meta.AhorroPorcentaje)
	}
}

func TestImagenJSONPreservaIDEncapsulado(t *testing.T) {
	img, err := NuevaImagen("img-99", "logo.png", "png", 0.5)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	raw, err := json.Marshal(img)
	if err != nil {
		t.Fatalf("error al serializar: %v", err)
	}
	var recuperada Imagen
	if err := json.Unmarshal(raw, &recuperada); err != nil {
		t.Fatalf("error al deserializar: %v", err)
	}
	if recuperada.ObtenerID() != "img-99" || recuperada.EstadoEntrega != EstadoEntregado {
		t.Errorf("datos restaurados incorrectos: %+v (id=%s)", recuperada, recuperada.ObtenerID())
	}
}
