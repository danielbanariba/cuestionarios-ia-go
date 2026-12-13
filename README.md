# Cuestionarios con IA (Go + React)

Aplicación full stack: guardas lecciones en PostgreSQL, un modelo de lenguaje genera un
cuestionario de opción múltiple a partir de cada lección, y lo resuelves con nota y una
explicación por pregunta que cita el texto de la lección.

**Demo en vivo:** https://demo-cuestionarios.danielbanariba.com
(la generación usa un modelo local, qwen3.6:27b en Ollama, y tarda uno o dos minutos;
hay un límite de 5 generaciones por hora por visitante).

**Documentación de la API:** https://demo-cuestionarios.danielbanariba.com/api/docs

![Lista de lecciones](docs/img/lecciones.png)

![Resultado de un cuestionario](docs/img/resultado.png)

## Stack

- **Backend:** Go 1.27, Gin, PostgreSQL 17 con pgx v5, Redis (Valkey) con go-redis, `log/slog`.
- **IA:** puerto `QuizGenerator` con tres adaptadores: Ollama (API nativa `/api/chat` con
  salida estructurada por JSON Schema), el SDK oficial de Anthropic para Go (salida
  estructurada con `output_config`) y uno determinista para pruebas y uso sin modelo.
- **Frontend:** React 19, TypeScript, Vite y React Router; CSS propio, sin librería de UI.
- **Pruebas:** 201 casos en Go (unitarias, HTTP con `httptest` e integración contra
  PostgreSQL y Redis reales) con el detector de carreras, y 44 en el frontend con Vitest y
  Testing Library.
- **Entrega:** imagen Docker multi-etapa (distroless, sin root), Docker Compose y GitHub
  Actions.

## Cómo ejecutarla

Con Docker y Ollama instalados (o sin Ollama, con el generador determinista):

```bash
docker compose up -d --build
docker compose run --rm --entrypoint /app/seed api   # carga 3 lecciones de ejemplo
# abre http://127.0.0.1:3022
```

Sin Ollama: `LLM_PROVIDER=fake docker compose up -d --build`. Con Anthropic:
`LLM_PROVIDER=anthropic ANTHROPIC_API_KEY=... docker compose up -d --build`.

En desarrollo, el backend y el frontend corren por separado:

```bash
DATABASE_URL='postgres://...' LLM_PROVIDER=fake go run ./cmd/api   # :8080
cd web && npm install && npm run dev                                # proxy /api -> :8080
```

Pruebas:

```bash
go test -race ./...                       # las de PostgreSQL y Redis se saltan sin las variables
TEST_DATABASE_URL='postgres://...' TEST_REDIS_URL='redis://...' go test -race ./...
cd web && npm test
```

Todas las variables de entorno están en `SPEC.md` (sección Config).

## Reglas de negocio

1. Una lección tiene título de 3 a 120 caracteres y contenido de 50 a 8,000.
2. Un cuestionario tiene de 3 a 10 preguntas; cada pregunta, exactamente 4 opciones
   distintas, una correcta y una explicación.
3. La salida del modelo no es confiable: si falta una pregunta o alguna no cumple la regla 2,
   el cuestionario queda `failed` y no se guarda nada a medias.
4. La generación es asíncrona: la API responde 202 con el cuestionario en `pending` y el
   frontend consulta cada 2 segundos hasta `ready` o `failed`. El túnel público corta las
   peticiones a los 100 s y el modelo local tarda más, así que no puede esperarse en la
   misma petición.
5. Las respuestas correctas y las explicaciones nunca salen en `GET /quizzes/{id}`; solo
   después de enviar un intento.
6. Un intento responde cada pregunta exactamente una vez, y solo se acepta sobre un
   cuestionario `ready`.
7. Cada visitante puede pedir 5 generaciones por hora; la sexta recibe 429 con
   `Retry-After`.

## Mapa de carpetas

```
cmd/api/                     arranque: configuración, adaptadores, servidor y apagado ordenado
cmd/seed/                    carga las lecciones de ejemplo si la tabla está vacía
internal/domain/             entidades, validaciones y cálculo de la nota (solo biblioteca estándar)
internal/app/                casos de uso (Service) y los puertos que necesita (ports.go)
internal/adapters/postgres/  repositorios con pgx y migraciones SQL embebidas
internal/adapters/llm/       prompt compartido, Ollama, Anthropic y generador determinista
internal/adapters/ratelimit/ límite por visitante en Redis y en memoria
internal/adapters/httpapi/   rutas Gin, DTOs, middleware y traducción de errores a HTTP
internal/config/             variables de entorno
docs/openapi.yaml            contrato OpenAPI 3.1
web/                         frontend React + TypeScript
```

## Cómo explicarlo en una entrevista

Para quien viene de Python o TypeScript, las equivalencias más útiles son: una
*interface* de Go se cumple sin declararlo (como un `Protocol` de Python o un tipo
estructural de TypeScript); una *goroutine* se parece a una tarea de `asyncio`, pero la
programa el runtime sobre varios hilos; `context.Context` cumple el papel de un
`AbortSignal`, que cancela todo lo que cuelga de él; Gin se parece a Express o a FastAPI.

| Concepto | Dónde vive | Por qué se hizo así |
| --- | --- | --- |
| Arquitectura hexagonal | `internal/domain`, `internal/app/ports.go`, `internal/adapters/*` | El dominio no importa nada fuera de la biblioteca estándar y el servicio solo conoce interfaces (puertos). Cambiar Ollama por Anthropic, o PostgreSQL por memoria en las pruebas, es cambiar el adaptador que se inyecta en `cmd/api/main.go`, sin tocar la lógica. |
| Validación del modelo | `internal/domain/quiz.go`, `internal/adapters/llm/prompt` | El modelo recibe un JSON Schema, pero igual se valida todo lo que devuelve: 4 opciones distintas, índice correcto en rango y la cantidad pedida. Un LLM puede equivocarse aunque se le pida un formato. |
| Generación asíncrona | `internal/app/service.go` | `RequestQuiz` guarda el cuestionario en `pending` y lanza una goroutine. Un semáforo (canal con capacidad) limita cuántas generaciones corren a la vez, y cada una tiene su `context.WithTimeout`. Después de tomar el semáforo se vuelve a revisar si el contexto se canceló, porque `select` elige al azar cuando dos casos están listos; esa carrera la encontró una prueba con `-race`. |
| Apagado ordenado | `cmd/api/main.go`, `Service.Shutdown` | Al recibir SIGTERM primero se deja de aceptar peticiones, luego se cancelan las generaciones en curso, que quedan `failed` con un mensaje claro. Al arrancar, lo que quedó `pending` de un proceso anterior se marca como fallido. |
| PostgreSQL | `internal/adapters/postgres` | pgx con pool de conexiones. Las migraciones son archivos SQL embebidos con `go:embed` y se aplican en una transacción con `pg_advisory_xact_lock`, así dos instancias no las corren a la vez. |
| Límite por visitante | `internal/adapters/ratelimit` | Ventana fija en Redis con un script Lua (incremento y expiración atómicos). Si Redis no responde, se rechaza la generación en vez de dejarla pasar sin límite. La IP sale de `CF-Connecting-IP` solo cuando la petición viene del túnel local. |
| API HTTP | `internal/adapters/httpapi` | Los handlers solo traducen HTTP a llamadas del servicio; los errores del dominio se convierten en un único formato JSON con mensajes en español. `httptest` prueba cada código de estado sin levantar un servidor. |
| IA con Anthropic | `internal/adapters/llm/anthropic` | Usa el SDK oficial con salida estructurada y revisa el `stop_reason` (`refusal` y `max_tokens` son errores). Se prueba contra un servidor falso con `option.WithBaseURL`. |
| Frontend | `web/src/api.ts`, `web/src/useQuizPolling.ts` | Un cliente tipado convierte cada error de la API (incluido `Retry-After`) en un objeto con su código. El polling vive en un hook que se detiene en `ready`, en `failed` y al salir de la pantalla. |
| Docker y despliegue | `Dockerfile`, `compose.yaml` | Una imagen de tres etapas (Node para el frontend, Go para los binarios, distroless para correr) sirve la API y el frontend compilado desde el mismo proceso. Ollama escucha solo en `127.0.0.1`, así que la API usa la red del host y también escucha solo en loopback; la URL pública entra por un túnel HTTPS. |
| CI | `.github/workflows/ci.yml` | En cada push corre `gofmt`, `go vet` y `go test -race` con PostgreSQL y Redis como servicios, y el build y las pruebas del frontend. |

## Flujo de trabajo

- Commits con Gitmoji + Conventional Commits en inglés: `templates/commit-template.en.git.txt`.
- Pull requests con la plantilla `.github/pull_request_template.md`, cuya checklist pide
  correr las pruebas en local y revisar línea por línea el código generado con IA antes de
  pedir revisión.
