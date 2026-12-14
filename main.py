"""Servicio de autenticación SIGRIC (FastAPI).

Responsabilidades:
  - Registrar usuarios (siempre con rol "usuario").
  - Iniciar sesión y emitir un token de sesión aleatorio con expiración.
  - Verificar tokens para que el servidor Go decida el acceso.

Protección de contraseñas: bcrypt (costo 12, sal aleatoria por contraseña).
Nunca se guarda ni se registra la contraseña en claro.
Los secretos se leen de variables de entorno; no están en el código.
"""
import logging
import os
import secrets
import threading
import time
from contextlib import asynccontextmanager
from typing import Optional

import bcrypt
from fastapi import FastAPI, Header, HTTPException
from pydantic import BaseModel, Field

COSTO_BCRYPT = int(os.getenv("SIGRIC_BCRYPT_COSTO", "12"))
DURACION_SESION = 15 * 60      # segundos
MAX_INTENTOS = 5               # fallos antes del bloqueo
DURACION_BLOQUEO = 60          # segundos

logging.basicConfig(level=logging.INFO, format="%(asctime)s [AUTH] %(message)s")
log = logging.getLogger("auth")

_lock = threading.Lock()
_usuarios: dict[str, dict] = {}     # nombre -> {"hash": bytes, "rol": str}
_sesiones: dict[str, dict] = {}     # token  -> {"usuario", "rol", "expira"}
_intentos: dict[str, dict] = {}     # nombre -> {"fallos", "bloqueado_hasta"}


def hashear(clave: str) -> bytes:
    return bcrypt.hashpw(clave.encode(), bcrypt.gensalt(rounds=COSTO_BCRYPT))


_HASH_FICTICIO = hashear("ficticio-no-valido")


def crear_usuario(nombre: str, clave: str, rol: str) -> bool:
    with _lock:
        if nombre in _usuarios:
            return False
        _usuarios[nombre] = {"hash": hashear(clave), "rol": rol}
        return True


def sembrar_usuarios() -> None:
    """Crea admin y operador a partir de variables de entorno (opcionales)."""
    for nombre, var, rol in (("admin", "SIGRIC_CLAVE_ADMIN", "admin"),
                             ("operador", "SIGRIC_CLAVE_USUARIO", "usuario")):
        clave = os.getenv(var)
        if clave and len(clave) >= 8:
            crear_usuario(nombre, clave, rol)
            log.info("USUARIO_SEMBRADO usuario=%s rol=%s", nombre, rol)
        else:
            log.warning("Variable %s no definida o con menos de 8 caracteres: %s no se crea", var, nombre)


@asynccontextmanager
async def lifespan(_app):
    sembrar_usuarios()
    yield


app = FastAPI(title="SIGRIC - Servicio de autenticación", lifespan=lifespan)


class Credenciales(BaseModel):
    usuario: str = Field(min_length=3, max_length=32, pattern=r"^[A-Za-z0-9_.-]+$")
    clave: str = Field(min_length=8, max_length=72)


class LoginIn(BaseModel):
    usuario: str = Field(max_length=32)
    clave: str = Field(max_length=72)


@app.get("/health")
def health() -> dict:
    return {"estado": "ok"}


@app.post("/register", status_code=201)
def register(c: Credenciales) -> dict:
    if not crear_usuario(c.usuario, c.clave, "usuario"):
        log.info("REGISTRO_RECHAZADO usuario=%s motivo=ya_existe", c.usuario)
        raise HTTPException(status_code=409, detail="el usuario ya existe")
    log.info("REGISTRO_OK usuario=%s rol=usuario", c.usuario)
    return {"mensaje": "usuario registrado"}


@app.post("/login")
def login(c: LoginIn) -> dict:
    ahora = time.time()
    with _lock:
        est = _intentos.setdefault(c.usuario, {"fallos": 0, "bloqueado_hasta": 0.0})
        if ahora < est["bloqueado_hasta"]:
            log.info("LOGIN_BLOQUEADO usuario=%s", c.usuario)
            raise HTTPException(status_code=429, detail="cuenta bloqueada temporalmente por intentos fallidos")
        u = _usuarios.get(c.usuario)
        hash_ = u["hash"] if u else _HASH_FICTICIO   # tiempo similar exista o no el usuario
    valido = bcrypt.checkpw(c.clave.encode(), hash_) and u is not None
    with _lock:
        if not valido:
            est["fallos"] += 1
            if est["fallos"] >= MAX_INTENTOS:
                est["bloqueado_hasta"] = time.time() + DURACION_BLOQUEO
                est["fallos"] = 0
            log.info("LOGIN_FALLIDO usuario=%s", c.usuario)
            raise HTTPException(status_code=401, detail="credenciales inválidas")
        est["fallos"] = 0
        token = secrets.token_hex(32)
        _sesiones[token] = {"usuario": c.usuario, "rol": u["rol"], "expira": time.time() + DURACION_SESION}
    log.info("LOGIN_OK usuario=%s rol=%s", c.usuario, u["rol"])
    return {"token": token, "rol": u["rol"], "expira_en": DURACION_SESION}


@app.get("/verify")
def verify(authorization: Optional[str] = Header(default=None)) -> dict:
    if not authorization or not authorization.startswith("Bearer "):
        raise HTTPException(status_code=401, detail="token ausente")
    token = authorization[len("Bearer "):]
    with _lock:
        s = _sesiones.get(token)
        if not s or time.time() > s["expira"]:
            _sesiones.pop(token, None)
            log.info("VERIFY_FALLIDO motivo=token_invalido_o_expirado")
            raise HTTPException(status_code=401, detail="token inválido o expirado")
        return {"usuario": s["usuario"], "rol": s["rol"]}
