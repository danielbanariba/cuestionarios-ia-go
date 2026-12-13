> **Escribir para quien revisa.** La descripción debe leerse en un minuto: qué cambia, por
> qué, y qué mirar con atención. Sin tablas, sin secciones decorativas, sin repetir lo que
> el diff ya muestra. Si no entra en pocas líneas, el PR es demasiado grande: dividirlo.
> El detalle técnico va en el issue o en el mensaje del commit.
>
> **Un diagrama cuando explique mejor que el texto.** Para flujos, orden de ejecución o
> relaciones entre componentes, un diagrama reemplaza párrafos: incluirlo en lugar de
> describirlos en prosa, no además de.

## 📝 Descripción
<!-- Resumen de los cambios realizados siguiendo el formato del commit template -->
<!-- Ejemplo: :sparkles: feat(api): agregar paginación a las lecciones -->

**Contexto detallado:**
<!-- Qué cambia y por qué, en pocas líneas. Mencionar incidencias vinculadas (Closes #123) -->

---

## 🧪 Verificación Técnica
- [ ] **Backend**: `gofmt -l .` no lista nada, `go vet ./...` pasa y `go test -race ./...` pasa con `TEST_DATABASE_URL` y `TEST_REDIS_URL` apuntando a un PostgreSQL y un Redis reales (sin ellas, esas pruebas se saltan).
- [ ] **Frontend**: `npm run build` y `npm test` pasan dentro de `web/`.
- [ ] **Contrato**: si cambió un endpoint, se actualizaron `SPEC.md`, `docs/openapi.yaml` y su copia `internal/adapters/httpapi/openapi.yaml`.
- [ ] **Esquema**: si cambió la base, hay una migración nueva en `internal/adapters/postgres/migrations/` y no se editó una ya aplicada.
- [ ] **Código generado con IA**: lo revisé línea por línea; cada regla nueva tiene una prueba que falla sin ella.

---

## 📸 Anexos (Opcional)
<!-- Adjuntar capturas de pantalla de la interfaz si aplica -->
