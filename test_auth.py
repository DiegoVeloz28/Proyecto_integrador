"""Pruebas del servicio de autenticación. Ejecutar: python -m pytest -v"""
import os

os.environ["SIGRIC_BCRYPT_COSTO"] = "4"   # solo para acelerar las pruebas
os.environ["SIGRIC_CLAVE_ADMIN"] = "ClaveAdminPrueba1"

import pytest
from fastapi.testclient import TestClient

import main


@pytest.fixture()
def cliente():
    main._usuarios.clear(); main._sesiones.clear(); main._intentos.clear()
    with TestClient(main.app) as c:
        yield c


def login(c, u, p):
    return c.post("/login", json={"usuario": u, "clave": p})


def test_registro_y_login_validos(cliente):
    assert cliente.post("/register", json={"usuario": "ana", "clave": "ClaveSegura-1"}).status_code == 201
    r = login(cliente, "ana", "ClaveSegura-1")
    assert r.status_code == 200 and len(r.json()["token"]) == 64 and r.json()["rol"] == "usuario"


def test_clave_incorrecta_y_usuario_inexistente(cliente):
    cliente.post("/register", json={"usuario": "ana", "clave": "ClaveSegura-1"})
    assert login(cliente, "ana", "otra-clave-xx").status_code == 401
    assert login(cliente, "fantasma", "otra-clave-xx").status_code == 401


def test_registro_duplicado_y_clave_corta(cliente):
    cliente.post("/register", json={"usuario": "ana", "clave": "ClaveSegura-1"})
    assert cliente.post("/register", json={"usuario": "ana", "clave": "ClaveSegura-1"}).status_code == 409
    assert cliente.post("/register", json={"usuario": "luis", "clave": "corta"}).status_code == 422


def test_no_se_puede_registrar_como_admin(cliente):
    cliente.post("/register", json={"usuario": "intruso", "clave": "ClaveSegura-1", "rol": "admin"})
    assert login(cliente, "intruso", "ClaveSegura-1").json()["rol"] == "usuario"


def test_verify_token_valido_invalido_y_ausente(cliente):
    tok = login(cliente, "admin", "ClaveAdminPrueba1").json()["token"]
    ok = cliente.get("/verify", headers={"Authorization": f"Bearer {tok}"})
    assert ok.status_code == 200 and ok.json() == {"usuario": "admin", "rol": "admin"}
    assert cliente.get("/verify", headers={"Authorization": "Bearer falso"}).status_code == 401
    assert cliente.get("/verify").status_code == 401


def test_bloqueo_por_fuerza_bruta(cliente):
    for _ in range(5):
        assert login(cliente, "admin", "mala-clave-xx").status_code == 401
    assert login(cliente, "admin", "ClaveAdminPrueba1").status_code == 429


def test_hash_bcrypt_sin_clave_en_claro(cliente):
    h = main._usuarios["admin"]["hash"].decode()
    assert h.startswith("$2b$") and "ClaveAdminPrueba1" not in h
    assert main.hashear("x1234567") != main.hashear("x1234567")   # sal aleatoria
