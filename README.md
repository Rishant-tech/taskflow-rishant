# TaskFlow — Backend Assignment

A production-quality REST API for task management built in Go. Submitted for the **Zomato - Greening India Tech** Backend engineering assignment.

---

## Tech Stack

| Layer | Choice |
|---|---|
| Language | Go 1.22 |
| Router | [chi](https://github.com/go-chi/chi) |
| Database | PostgreSQL 16 |
| Driver | pgx/v5 (pgxpool) |
| Migrations | golang-migrate (embedded, auto-run on startup) |
| Auth | JWT (golang-jwt/v5) + bcrypt (cost 12) |
| Logging | slog (stdlib, JSON output) |

---

## Running Locally

```bash
git clone <your-repo-url>
cd taskflow-rishant

# Copy env (defaults work out of the box)
cp .env.example .env

# Start everything — DB + API + auto-migrations + seed
docker compose up --build
```

The API is available at **http://localhost:4000**

To stop:
```bash
docker compose down          # keep data
docker compose down -v       # destroy data volume too
```

---

## Migrations

Migrations run **automatically on API startup** using golang-migrate with embedded SQL files. No manual steps needed.

Migration files: `backend/migrations/`

- `000001_init.up.sql` — creates `users`, `projects`, `tasks` tables + indexes
- `000001_init.down.sql` — drops all tables

---

## Seed / Test Credentials

When `SEED_ON_START=true` (default), the API seeds on first boot:

| Field | Value |
|---|---|
| Email | `alice@taskflow.dev` |
| Password | `Password123!` |

Seed creates: 1 user, 1 project ("Website Redesign"), 3 tasks (todo / in_progress / done).

---

## API Reference

**Base URL:** `http://localhost:4000`

All protected endpoints require: `Authorization: Bearer <token>`

### Auth

| Method | Path | Description |
|---|---|---|
| POST | `/auth/register` | Register a new user |
| POST | `/auth/login` | Login, returns JWT |

**Register / Login response:**
```json
{
  "token": "<jwt>",
  "user": { "id": "uuid", "name": "Alice Johnson", "email": "alice@taskflow.dev", "created_at": "..." }
}
```

### Projects

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/projects` | ✅ | List accessible projects |
| POST | `/projects` | ✅ | Create project |
| GET | `/projects/:id` | ✅ | Project details + tasks |
| PATCH | `/projects/:id` | ✅ Owner only | Update name/description |
| DELETE | `/projects/:id` | ✅ Owner only | Delete project + tasks |

### Tasks

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/projects/:id/tasks` | ✅ | List tasks (filter: `?status=todo&assignee=uuid`) |
| POST | `/projects/:id/tasks` | ✅ | Create task |
| PATCH | `/tasks/:id` | ✅ | Update any task field |
| DELETE | `/tasks/:id` | ✅ Owner or creator | Delete task |

**Create Task body:**
```json
{
  "title": "Required",
  "description": "Optional",
  "status": "todo|in_progress|done",
  "priority": "low|medium|high",
  "assignee_id": "uuid (optional)",
  "due_date": "2026-04-15 (optional, YYYY-MM-DD)"
}
```

**Update Task body** — all fields optional, send only what to change:
```json
{
  "status": "done",
  "assignee_id": ""
}
```
Send `assignee_id: ""` or `due_date: ""` to clear those fields.

### Error Format

```json
{ "error": "validation failed", "fields": { "email": "is required" } }   // 400
{ "error": "unauthorized" }                                                // 401
{ "error": "forbidden" }                                                   // 403
{ "error": "not found" }                                                   // 404
```

---

## Architecture Decisions

**Single binary, embedded migrations** — The API binary embeds migration SQL files using Go's `embed` package. On startup it runs `migrate.Up()` (idempotent). This eliminates the need for an external migrate CLI or init container, keeping the Docker setup simple.

**pgx/v5 pool directly** — Using `pgxpool` without the `database/sql` wrapper gives access to PostgreSQL-native types (pgtype.UUID, pgtype.Date) and better performance. The trade-off is pgx-specific scanning code instead of generic `sql.Scanner`.

**Chi router** — Chosen over gin/echo for its idiomatic use of stdlib `net/http`. Zero magic, composable middlewares, and compatible with any stdlib-based middleware.

**Separate `creator_id` on tasks** — The spec requires "project owner or task creator" for deletes. Since the data model didn't include creator tracking, I added `creator_id` to the tasks table. This is surfaced in API responses.

**Seed via Go, not SQL migration** — Seed data contains a bcrypt hash which can't be generated in pure SQL without pgcrypto (and even then the format differs from Go's bcrypt). Instead, the API seeds using Go's `bcrypt` package on startup if `SEED_ON_START=true` and no users exist (idempotent).

**Accessible projects** — `GET /projects` returns projects where the user is owner **or** is assigned to at least one task. This matches the spec's intent of "accessible projects."

---

## What I'd Do With More Time

- **Pagination** on list endpoints (`?page=&limit=`)
- **`GET /projects/:id/stats`** — task counts grouped by status and assignee
- **Integration tests** — table-driven tests for auth flow, project CRUD, task CRUD using testcontainers-go
- **Refresh tokens** — current JWTs are stateless 24h tokens; a refresh token flow would be more production-ready
- **Rate limiting** — especially on `/auth/login` to prevent brute force
- **Input sanitisation** — currently trusting JSON decoder; would add max body size limit

---

## Postman Collection

Import [`taskflow.postman_collection.json`](./taskflow.postman_collection.json) to get all endpoints pre-configured with environment variables for `base_url` and `token`.
