"""Evidencia de protección de contraseñas. Ejecutar: python demo_hash.py"""
import os
import bcrypt
import main

clave = os.getenv("SIGRIC_CLAVE_ADMIN", "")
if len(clave) < 8:
    raise SystemExit("Defina SIGRIC_CLAVE_ADMIN (mínimo 8 caracteres)")
a, b = main.hashear(clave), main.hashear(clave)
print("=== Protección de contraseñas: bcrypt ===")
print("Hash almacenado usuarioA:", a.decode())
print("Hash almacenado usuarioB:", b.decode())
print("Algoritmo y costo (prefijo):", a.decode()[:7], "-> bcrypt, costo", main.COSTO_BCRYPT)
print("Longitud del hash:", len(a), "caracteres")
print("¿El hash contiene la clave en claro?:", clave.encode() in a)
print("¿Misma clave, hashes distintos (sal aleatoria)?:", a != b)
print("¿Verificación con clave correcta?:", bcrypt.checkpw(clave.encode(), a))
print("¿Verificación con clave incorrecta?:", bcrypt.checkpw(b"clave-incorrecta", a))
