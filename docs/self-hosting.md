# Self-hosting

## Generic Docker

```bash
git clone <repository>
cd clippy
cp .env.example .env
docker compose up -d --build
```

Data directory defaults to `./data` via `CLIPPY_DATA_DIR`.

Published port: `127.0.0.1:8080` only.

Create a device token:

```bash
docker compose exec clippyd clippyd token create --name workstation
```

Point the CLI at `http://127.0.0.1:8080` (or your reverse-proxied HTTPS URL).

## Reverse proxy / TLS

Terminate TLS in Traefik, Caddy, nginx, etc. Forward to container port `8080`.

Example Traefik labels are in `deploy/compose.io.example.yaml`:

- Host rule (exact hostname)
- `websecure` entrypoint
- certresolver (e.g. `letsencrypt`)
- No BasicAuth (Clippy uses Bearer tokens)

Copy that file to `compose.override.yaml` on hosts that use an external `proxy` network (gitignored).

## Data layout

```text
$data/
  db/clippy.sqlite
  objects/
  tmp/
  backups/
```

## Update

```bash
git pull
docker compose up -d --build
```

## Backup / restore

```bash
docker compose exec clippyd clippyd backup
docker compose exec clippyd clippyd backup verify /data/backups/….tar
```

Restore only into an **empty** data directory (see operations guide). Never overwrite a live dataset automatically.
