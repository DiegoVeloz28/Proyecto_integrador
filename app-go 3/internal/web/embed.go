// Package web embebe la interfaz web ligera de SIGRIC dentro del binario Go.
package web

import _ "embed"

// IndexHTML contiene el panel web para registro, login, subida de fotos de entrega y consulta.
//
//go:embed index.html
var IndexHTML []byte
