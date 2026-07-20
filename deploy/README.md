# Deploy notes

## Portable

Use the repository root `compose.yaml` with `.env` from `.env.example`.

## This host (io.speler29.nl)

1. Copy `deploy/compose.io.example.yaml` ideas into a gitignored `compose.override.yaml`.
2. Set `CLIPPY_DATA_DIR=/srv/data/apps/clippy` and `CLIPPY_PUBLIC_URL=https://clippy.io.speler29.nl` in `.env`.
3. Attach to the external Docker network `proxy`.
4. Traefik labels: exact `Host(...)`, entrypoint `websecure`, certresolver `letsencrypt`, port `8080`.
5. Do not add Traefik BasicAuth; Clippy uses Bearer device tokens.

```bash
cd /path/to/clippy
docker compose up -d --build
docker compose exec clippyd clippyd token create --name workstation
```
