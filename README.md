# Delegator – Tezos Delegation Service Demo
A lightning-fast Go-based service that ingests **all** applied Tezos delegation operations and exposes them through a clean, paginated HTTP API. Operations that failed on chain are left out; withdrawals (removing the baker) are included.

**Why Delegator?**
* 🚀 **15s full sync**: Backfill 760k+ delegations in seconds
* ⚡ **<1 ms API**: Sub-millisecond responses with GitHub-style pagination
* 🧪 **92% test coverage**: Fast, real-world tests against the live TzKT API
* 🎯 **Exactly-once**: Resumable ingestion with graceful failure handling
* 💻 **One-command launch**: `make run` spins up everything with Docker Compose

---
## 🔧 Prerequisites
* **Go** ≥ 1.27.5, which go.work requires (1.27.0 and 1.27.1 miscount coverage, [golang/go#80974](https://github.com/golang/go/issues/80974); 1.27.4 fixes a `net/http` server crash, GO-2026-6859; 1.27.5 fixes four reachable standard-library vulnerabilities). The nix flake provides it; see [CONTRIBUTING.md](CONTRIBUTING.md) for upgrades
* **Docker** + **Docker Compose**
* **Nix + direnv** (optional): `nix develop` / `use flake` pins Go and adds gopls, delve and pre-commit, and installs the git hooks on entry

## 🚀 Quick Start
💡 **Tip:** Run `make help` to see all available commands and targets.
### Full Data Sync
1. **Start all services** (migrator, scraper, web API, PostgreSQL): `make run` or `make run-demo`  for a lightweight demo dataset 
   * Postgres keeps its data in memory, so every start is a fresh one. If it restarts while the stack is up, the tables are gone: the API returns 500 and `/healthz` 503 until you run the same `make` command again, which reloads the data
2. Watch the scraper in action: `docker compose logs -f scraper`
3. **Query the API:**
   * **Happy path:** `curl "localhost:8080/xtz/delegations?page=2&per_page=10&year=2025"`
   * **Next pages:** `curl -i "localhost:8080/xtz/delegations?per_page=10"` and follow the `Link` header's `rel="next"` URL. Like GitHub's API, links carry opaque cursors (`after`/`before`), so paging never skips or repeats delegations while new ones arrive. A `page` number can jump at most 100,000 delegations deep (e.g. page 1,001 at `per_page=100`); beyond that, follow the cursor links.
   * **Error example:** `curl "localhost:8080/xtz/delegations?page=1&per_page=10&year=2100"`

## 🧪 Running Tests & Quality Gates
1. **Dev tools**: nothing to install. The Makefile pins golangci-lint and go-cover-treemap and runs them with `go run pkg@version` (compiled on first use, then cached), never from your PATH. Optionally `make hooks` installs the pre-commit hooks (needs `pre-commit`)
2. **Start Postgres** (acceptance tests need a real database): `docker compose up -d postgres`
3. **Format, lint, and run tests**: `make check`
4. **View coverage**:
   * Text: `make coverage`
   * HTML: `make coverage-html` 
   * Visual treemap: `make coverage-svg`

Acceptance tests connect via `TEST_DATABASE_URL` (default: `localhost:5432`, matching a host-run `docker compose up -d postgres`). Inside the devcontainer this is pre-wired to the `postgres` service name instead — see [DEVELOPMENT.md §6.3](DEVELOPMENT.md#63-running-acceptance-tests-localhost-vs-devcontainer) for details.

**CI and dependency updates.** GitHub Actions runs `make`, the coverage report and a build of the service images on every push and on pull requests (forks run with a read-only token and no secrets). [Renovate](renovate.json) proposes dependency updates weekly and automerges them once CI is green, after a 3-day wait for new releases; major versions, `flake.lock`, devcontainer and security updates open a PR for review instead. Go patch releases are automerged too, as soon as they are out, for the Go that ships (the Dockerfiles' builder image and CI's `go-version`, bumped together); a new Go minor opens a PR, and the dev shell and the `go` line in go.work/go.mod are upgraded by hand (see [CONTRIBUTING.md](CONTRIBUTING.md#upgrading-go)).

## 📝 Log Samples
A sneak peek at the logs tail:  `docker compose logs -f <service>`:
### Scraper
```bash
scraper-1  | time="29.12.2026 12:24:05" level=INFO msg="Starting delegation scraper service" chunkSize=1000 version=main date=2026-12-29T12:00:00Z
scraper-1  | time="29.12.2026 12:24:05" level=INFO msg="Backfill started" startedAt="29.12.2026 12:24:05" checkpointLevel=9532510
scraper-1  | time="29.12.2026 12:24:06" level=INFO msg="Backfill batch completed" fetched=999 checkpointLevel=9605764 chunkSize=1000
scraper-1  | time="29.12.2026 12:24:06" level=INFO msg="Backfill batch completed" fetched=999 checkpointLevel=9635669 chunkSize=1000
...
scraper-1  | time="29.12.2026 12:24:11" level=INFO msg="Backfill batch completed" fetched=401 checkpointLevel=16450662 chunkSize=1000
scraper-1  | time="29.12.2026 12:24:11" level=INFO msg="Backfill completed" totalProcessed=28368 duration=5.523767933s
scraper-1  | time="29.12.2026 12:24:11" level=INFO msg="Polling started" interval=10s
scraper-1  | time="29.12.2026 12:24:21" level=INFO msg="Polling cycle completed, no new records"
```

### Migrator
```bash
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Starting database migrator service" migrationsDir=/migrations initialCheckpoint=9532510 version=main date=2026-12-29T12:00:00Z
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Applying database migrations"
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Database migrations applied successfully"
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Initializing checkpoint" checkpoint=9532510
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Checkpoint initialized successfully"
migrator-1  | time="29.12.2026 12:24:05" level=INFO msg="Database migrator completed successfully"
```

### Web
```bash
web-1  | time="20.07.2025 12:38:38" level=INFO msg="Delegator Web API Service starting" version=main-029fe52 date=2025-07-20T12:38:28Z
web-1  | time="20.07.2025 12:38:38" level=INFO msg="Server started" addr=0.0.0.0:8080
web-1  | time="20.07.2025 12:41:04" level=INFO msg=HTTP method=GET uri="/xtz/delegations?page=1&per_page=10&year=2025" status=200 duration=3.812026ms bytes_in=0 bytes_out=1276
web-1  | time="20.07.2025 12:41:22" level=INFO msg=HTTP method=GET uri="/xtz/delegations?page=1&per_page=10&year=2017" status=400 duration=162.584µs bytes_in=0 bytes_out=63 error="invalid year: year out of valid range"
web-1  | time="20.07.2025 12:41:34" level=INFO msg=HTTP method=GET uri="/xtz/delegations?page=1&per_page=10&year=2100" status=400 duration=62.584µs bytes_in=0 bytes_out=63 error="invalid year: year out of valid range"
web-1  | time="20.07.2025 12:41:50" level=INFO msg=HTTP method=GET uri="/xtz/delegations?page=1&per_page=10000" status=400 duration=80.792µs bytes_in=0 bytes_out=101 error="invalid per_page: per_page exceeds maximum limit: must be between 1 and 100"
```

---

## 📖 Learn More

- **Exercise Brief**: [TASK.md](TASK.md)
- **Development Journey**: [DEVELOPMENT.md](DEVELOPMENT.md)
- **Requirements & Scope**: [REQUIREMENTS.md](REQUIREMENTS.md)
- **Architecture & Design**: [ARCHITECTURE.md](ARCHITECTURE.md)

---

## 📜 License

Released under the MIT License.
