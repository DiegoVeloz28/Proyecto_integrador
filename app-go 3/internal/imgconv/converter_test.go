package imgconv

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func crearImagenSintetica(ancho, alto int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, ancho, alto))
	for y := 0; y < alto; y++ {
		for x := 0; x < ancho; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / ancho),
				G: uint8((y * 255) / alto),
				B: uint8(((x + y) * 127) / (ancho + alto)),
				A: 255,
			})
		}
	}
	return img
}

func TestOptimizarPNGGrandeReduceEspacioYRedimensiona(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, crearImagenSintetica(2000, 1000)); err != nil {
		t.Fatalf("error generando PNG de prueba: %v", err)
	}

	res, err := OptimizarParaWeb(&buf, 1280, 75)
	if err != nil {
		t.Fatalf("no se esperaba error al optimizar PNG: %v", err)
	}
	if res.FormatoOriginal != "png" || res.FormatoSalida != "jpg" {
		t.Errorf("formatos inesperados: orig=%s salida=%s", res.FormatoOriginal, res.FormatoSalida)
	}
	if res.Ancho != 1280 || res.Alto != 640 {
		t.Errorf("dimensiones esperadas 1280x640, obtenidas %dx%d", res.Ancho, res.Alto)
	}
	if res.TamanoOptimizado >= res.TamanoOriginal {
		t.Errorf("se esperaba reducción de tamaño: original=%d optimizado=%d", res.TamanoOriginal, res.TamanoOptimizado)
	}
}

func TestOptimizarJPGValido(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, crearImagenSintetica(800, 600), &jpeg.Options{Quality: 98}); err != nil {
		t.Fatalf("error generando JPG de prueba: %v", err)
	}

	res, err := OptimizarParaWeb(&buf, 1280, 75)
	if err != nil {
		t.Fatalf("error optimizando JPG: %v", err)
	}
	if res.Ancho != 800 || res.Alto != 600 {
		t.Errorf("no debía escalar hacia arriba: obtenido %dx%d", res.Ancho, res.Alto)
	}
	if res.TamanoOptimizado >= res.TamanoOriginal {
		t.Errorf("se esperaba compresión sobre JPG calidad 98: orig=%d opt=%d", res.TamanoOriginal, res.TamanoOptimizado)
	}
}

func TestRechazaArchivoFalsoNoImagen(t *testing.T) {
	if _, err := OptimizarParaWeb(strings.NewReader("%PDF-1.7 contenido falso"), 1280, 75); err == nil {
		t.Error("se esperaba error al intentar optimizar un PDF disfrazado")
	}
}
