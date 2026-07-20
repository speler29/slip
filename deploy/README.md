# Deploy notes

## Portable

Use the repository root `compose.yaml` with `.env` from `.env.example`.

## This host (io.speler29.nl)

```text
/srv/stacks/slip/          # git repository
/srv/data/slip/            # SQLite + objects
/srv/secrets/slip.env      # runtime env (mode 600, not in git)
```

1. Copy ideas from `deploy/compose.io.example.yaml` into gitignored `compose.override.yaml`.
2. Project `.env` sets `SLIP_ENV_FILE=/srv/secrets/slip.env` and `SLIP_DATA_DIR=/srv/data/slip`.
3. Traefik: exact `Host(\`slip.io.speler29.nl\`)`, entrypoint `websecure`, certresolver `letsencrypt`, port `8080`, network `proxy`.
4. No Traefik BasicAuth — Slip uses Bearer device tokens.

```bash
cd /srv/stacks/slip
docker compose up -d --build
docker compose exec slipd slipd token create --name workstation
```
