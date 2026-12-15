// Package imgconv convierte y optimiza imágenes JPG y PNG a una versión ligera
// lista para servirse en la web usando exclusivamente la biblioteca estándar de Go.
package imgconv

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Registra el decodificador PNG
	"io"
)

const (
	// AnchoMaximoWeb limita el ancho máximo para reducir drásticamente el peso en la web.
	AnchoMaximoWeb = 1280
	// CalidadJPEGWeb equilibra nitidez visual y bajo consumo de espacio/ancho de banda.
	CalidadJPEGWeb = 75
	// TamanoMaximoEntrada limita las subidas a 15 MB por seguridad.
	TamanoMaximoEntrada = 15 << 20
)

// Resultado resume el archivo optimizado y el ahorro de espacio obtenido.
type Resultado struct {
	Datos            []byte
	FormatoOriginal  string
	FormatoSalida    string
	Ancho            int
	Alto             int
	TamanoOriginal   int
	TamanoOptimizado int
	AhorroPorcentaje float64
}

// Resolucion devuelve el tamaño final en formato ANCHOxALTO.
func (r Resultado) Resolucion() string {
	return fmt.Sprintf("%dx%d", r.Ancho, r.Alto)
}

// OptimizarParaWeb decodifica una imagen real JPG o PNG, valida su formato binario,
// la redimensiona proporcionalmente si excede maxAncho, aplana transparencias sobre
// fondo blanco y la comprime como JPEG optimizado para servidor web (sin metadatos EXIF).
func OptimizarParaWeb(r io.Reader, maxAncho, calidad int) (*Resultado, error) {
	if maxAncho <= 0 {
		maxAncho = AnchoMaximoWeb
	}
	if calidad < 20 || calidad > 95 {
		calidad = CalidadJPEGWeb
	}

	original, err := io.ReadAll(io.LimitReader(r, TamanoMaximoEntrada+1))
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer la imagen: %w", err)
	}
	if len(original) == 0 {
		return nil, errors.New("el archivo de imagen está vacío")
	}
	if len(original) > TamanoMaximoEntrada {
		return nil, errors.New("la imagen supera el tamaño máximo permitido (15 MB)")
	}

	img, formato, err := image.Decode(bytes.NewReader(original))
	if err != nil {
		return nil, errors.New("el archivo no es una imagen JPG o PNG válida")
	}
	if formato != "jpeg" && formato != "png" {
		return nil, fmt.Errorf("formato %q no soportado: solo se permiten JPG y PNG", formato)
	}

	// Normalizar sobre fondo blanco (necesario para PNG con canal alfa) y redimensionar si es grande.
	rgba := aplanarSobreBlanco(img)
	b := rgba.Bounds()
	ancho, alto := b.Dx(), b.Dy()
	if ancho <= 0 || alto <= 0 {
		return nil, errors.New("dimensiones de imagen inválidas")
	}

	if ancho > maxAncho {
		nuevoAlto := int(float64(alto) * (float64(maxAncho) / float64(ancho)))
		if nuevoAlto < 1 {
			nuevoAlto = 1
		}
		rgba = redimensionarBilineal(rgba, maxAncho, nuevoAlto)
		ancho, alto = maxAncho, nuevoAlto
	}

	var salida bytes.Buffer
	if err := jpeg.Encode(&salida, rgba, &jpeg.Options{Quality: calidad}); err != nil {
		return nil, fmt.Errorf("error al comprimir imagen para web: %w", err)
	}

	optBytes := salida.Bytes()
	ahorro := 0.0
	if len(original) > 0 {
		ahorro = (1.0 - float64(len(optBytes))/float64(len(original))) * 100.0
	}

	formatoOrig := formato
	if formatoOrig == "jpeg" {
		formatoOrig = "jpg"
	}

	return &Resultado{
		Datos:            optBytes,
		FormatoOriginal:  formatoOrig,
		FormatoSalida:    "jpg",
		Ancho:            ancho,
		Alto:             alto,
		TamanoOriginal:   len(original),
		TamanoOptimizado: len(optBytes),
		AhorroPorcentaje: ahorro,
	}, nil
}

func aplanarSobreBlanco(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// redimensionarBilineal escala una imagen RGBA con interpolación bilineal en Go puro.
func redimensionarBilineal(src *image.RGBA, dstW, dstH int) *image.RGBA {
	srcB := src.Bounds()
	srcW, srcH := srcB.Dx(), srcB.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	escalaX := float64(srcW) / float64(dstW)
	escalaY := float64(srcH) / float64(dstH)

	for y := 0; y < dstH; y++ {
		srcY := (float64(y)+0.5)*escalaY - 0.5
		if srcY < 0 {
			srcY = 0
		}
		y0 := int(srcY)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		dy := srcY - float64(y0)

		for x := 0; x < dstW; x++ {
			srcX := (float64(x)+0.5)*escalaX - 0.5
			if srcX < 0 {
				srcX = 0
			}
			x0 := int(srcX)
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			dx := srcX - float64(x0)

			i00 := src.PixOffset(x0, y0)
			i10 := src.PixOffset(x1, y0)
			i01 := src.PixOffset(x0, y1)
			i11 := src.PixOffset(x1, y1)

			w00 := (1 - dx) * (1 - dy)
			w10 := dx * (1 - dy)
			w01 := (1 - dx) * dy
			w11 := dx * dy

			di := dst.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				val := float64(src.Pix[i00+c])*w00 +
					float64(src.Pix[i10+c])*w10 +
					float64(src.Pix[i01+c])*w01 +
					float64(src.Pix[i11+c])*w11
				dst.Pix[di+c] = uint8(val + 0.5)
			}
			dst.Pix[di+3] = 255
		}
	}
	return dst
}
