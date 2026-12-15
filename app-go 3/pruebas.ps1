# Pruebas de seguridad y funcionales (PowerShell). Requiere el servidor Go (cmd/server) corriendo en 8080.
# Defina SIGRIC_CLAVE_ADMIN y SIGRIC_CLAVE_USUARIO (las mismas que uso al iniciar cmd/server).
# Opcional: $env:SIGRIC_URL (por defecto http://localhost:8080) y $env:SIGRIC_CA (certificado, si usa HTTPS).
$base = if ($env:SIGRIC_URL) { $env:SIGRIC_URL } else { "http://localhost:8080" }
$tmp  = Join-Path $env:TEMP "resp_sigric.txt"
$cuerpoTmp = Join-Path $env:TEMP "cuerpo_sigric.json"
$sinBom = New-Object System.Text.UTF8Encoding $false

function Req($metodo, $ruta, $token, $json) {
    $a = @('-s', '-o', $tmp, '-w', '%{http_code}', '--ssl-no-revoke', '-X', $metodo, "$base$ruta")
    if ($env:SIGRIC_CA) { $a += @('--cacert', $env:SIGRIC_CA) }
    if ($token) { $a += @('-H', "Authorization: Bearer $token") }
    if ($json) {
        [System.IO.File]::WriteAllText($cuerpoTmp, $json, $sinBom)
        $a += @('-H', 'Content-Type: application/json', '--data-binary', "@$cuerpoTmp")
    }
    $codigo = & curl.exe @a
    $cuerpo = ""
    if (Test-Path $tmp) { $cuerpo = Get-Content $tmp -Raw -Encoding UTF8 -ErrorAction SilentlyContinue }
    if ($null -eq $cuerpo) { $cuerpo = "" }
    return [pscustomobject]@{ Codigo = "$codigo"; Cuerpo = $cuerpo.Trim() }
}

function Mostrar($id, $esperado, $r, $detalle) {
    $estado = if ($r.Codigo -eq "$esperado") { "OK" } else { "FALLO" }
    $texto = $r.Cuerpo
    if ($detalle) { $texto = $detalle }
    if ($texto.Length -gt 70) { $texto = $texto.Substring(0, 70) }
    Write-Host ("{0,-5} | esperado: {1} | obtenido: {2} | {3} | {4}" -f $id, $esperado, $r.Codigo, $estado, $texto)
}

function Campo($r, $nombre) {
    try { return ($r.Cuerpo | ConvertFrom-Json).$nombre } catch { return "" }
}

if (-not $env:SIGRIC_CLAVE_ADMIN -or -not $env:SIGRIC_CLAVE_USUARIO) {
    Write-Host "Defina SIGRIC_CLAVE_ADMIN y SIGRIC_CLAVE_USUARIO antes de ejecutar." -ForegroundColor Red
    exit 1
}
$J = { param($u, $c) (@{ usuario = $u; clave = $c } | ConvertTo-Json -Compress) }
$JR = { param($u, $c, $cod) (@{ usuario = $u; clave = $c; codigo_registro = $cod } | ConvertTo-Json -Compress) }

Write-Host "== P1 login valido (admin y operador) =="
$r = Req "POST" "/login" $null (& $J "admin" $env:SIGRIC_CLAVE_ADMIN); $TA = Campo $r "token"
Mostrar "P1" 200 $r ("token recibido (" + "$TA".Length + " caracteres)")
$r = Req "POST" "/login" $null (& $J "operador" $env:SIGRIC_CLAVE_USUARIO); $TU = Campo $r "token"
Mostrar "P1b" 200 $r ("token operador (" + "$TU".Length + " caracteres)")

Write-Host "== P2 clave incorrecta =="
Mostrar "P2" 401 (Req "POST" "/login" $null (& $J "admin" "incorrecta123"))
Write-Host "== P3 usuario inexistente =="
Mostrar "P3" 401 (Req "POST" "/login" $null (& $J "fantasma" "incorrecta123"))
Write-Host "== P4 recurso protegido sin token =="
Mostrar "P4" 401 (Req "GET" "/imagenes" $null $null)
Write-Host "== P5 token falso =="
Mostrar "P5" 401 (Req "GET" "/imagenes" "0000" $null)
Write-Host "== P6 operador lista (permitido) =="
Mostrar "P6" 200 (Req "GET" "/imagenes" $TU $null)
Write-Host "== P7 operador registra entrega (permitido) =="
Mostrar "P7" 201 (Req "POST" "/imagenes" $TU '{"nombre":"a.jpg","formato":"jpg","peso_mb":1,"codigo_paquete":"PKG-OP1"}')
Write-Host "== P8 admin crea imagen de entrega (permitido) =="
$r = Req "POST" "/imagenes" $TA '{"nombre":"entrega.jpg","formato":"jpg","peso_mb":2.5,"codigo_paquete":"PKG-001"}'
Mostrar "P8" 201 $r; $ID = Campo $r "id"
Write-Host "== P9 admin sube .pdf (validacion) =="
Mostrar "P9" 400 (Req "POST" "/imagenes" $TA '{"nombre":"doc.pdf","formato":"pdf","peso_mb":1}')
Write-Host "== P10 peso negativo =="
Mostrar "P10" 400 (Req "POST" "/imagenes" $TA '{"nombre":"x.png","formato":"png","peso_mb":-3}')
Write-Host "== P11 consultar por ID (operador) =="
Mostrar "P11" 200 (Req "GET" "/imagenes/$ID" $TU $null)
Write-Host "== P12 operador intenta renombrar (denegado) =="
Mostrar "P12" 403 (Req "PUT" "/imagenes/$ID" $TU '{"nombre":"hack.jpg"}')
Write-Host "== P13 admin renombra =="
Mostrar "P13" 200 (Req "PUT" "/imagenes/$ID" $TA '{"nombre":"renombrada.jpg"}')
Write-Host "== P14 operador intenta eliminar (denegado) =="
Mostrar "P14" 403 (Req "DELETE" "/imagenes/$ID" $TU $null)
Write-Host "== P15 admin elimina =="
Mostrar "P15" 200 (Req "DELETE" "/imagenes/$ID" $TA $null)
Write-Host "== P16 consultar imagen eliminada (404) =="
Mostrar "P16" 404 (Req "GET" "/imagenes/$ID" $TA $null)
Write-Host "== P17 JSON malformado =="
Mostrar "P17" 400 (Req "POST" "/imagenes" $TA '{nombre:')

Write-Host "== P18 registro protegido por codigo de administrador =="
$nuevo = "prueba" + (Get-Random -Maximum 99999)
Mostrar "P18a" 403 (Req "POST" "/registro" $null (& $JR $nuevo "ClaveSegura-9" ""))
Mostrar "P18b" 403 (Req "POST" "/codigos-registro" $TU $null)
$rCod = Req "POST" "/codigos-registro" $TA $null; $COD = Campo $rCod "codigo"
Mostrar "P18c" 201 $rCod ("codigo generado: " + $COD)
Mostrar "P18d" 400 (Req "POST" "/registro" $null (& $JR ($nuevo + "x") "corta" $COD))
Mostrar "P18e" 201 (Req "POST" "/registro" $null (& $JR $nuevo "ClaveSegura-9" $COD))
Mostrar "P18f" 403 (Req "POST" "/registro" $null (& $JR ($nuevo + "y") "ClaveSegura-9" $COD))

Write-Host "== P19 fuerza bruta: 6 intentos fallidos sobre 'operador' =="
for ($i = 1; $i -le 6; $i++) {
    $r = Req "POST" "/login" $null (& $J "operador" "mala$i")
    Write-Host ("intento {0} -> {1}" -f $i, $r.Codigo)
}
Write-Host "== P20 tras el bloqueo, ni la clave correcta entra =="
Mostrar "P20" 429 (Req "POST" "/login" $null (& $J "operador" $env:SIGRIC_CLAVE_USUARIO))

Write-Host "== P21 operador intenta listar usuarios (denegado por rol) =="
Mostrar "P21" 403 (Req "GET" "/usuarios" $TU $null)
Write-Host "== P22 admin lista usuarios (permitido) =="
Mostrar "P22" 200 (Req "GET" "/usuarios" $TA $null)

Write-Host "== P23 usuario sube entrega 'Dominos 123', admin lo elimina y apartado clientes la sigue viendo =="
$rTmp = Req "POST" "/login" $null (& $J $nuevo "ClaveSegura-9"); $TT = Campo $rTmp "token"
$rEnt = Req "POST" "/imagenes" $TT '{"nombre":"Dominos 123.jpg","formato":"jpg","peso_mb":1.2,"codigo_paquete":"DOM-123"}'
Mostrar "P23a" 201 $rEnt
Mostrar "P23b" 200 (Req "DELETE" "/usuarios/$nuevo" $TA $null)
Mostrar "P23c" 401 (Req "GET" "/imagenes" $TT $null)
Mostrar "P23d" 200 (Req "GET" "/clientes/consulta?nombre=Dominos%20123" $null $null)
Mostrar "P23e" 404 (Req "GET" "/clientes/consulta?nombre=Dominos" $null $null)
