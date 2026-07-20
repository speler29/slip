# Operations

## Health

```bash
curl -fsS https://slip.example/healthz
curl -fsS https://slip.example/readyz
docker compose ps
```

## Logs

```bash
docker compose logs -f --tail=200 slipd
```

Logs must never contain tokens, Authorization headers, bodies, or keys.

## Token management

```bash
docker compose exec slipd slipd token create --name phone
docker compose exec slipd slipd token list
docker compose exec slipd slipd token revoke <device-id>
```

## Prune

```bash
docker compose exec slipd slipd prune
```

Expired slots (when retention > 0) are also pruned periodically inside the process.

## Backup

```bash
./scripts/backup-server.sh
docker compose exec slipd slipd backup --output /data/backups/slip-manual.tar
docker compose exec slipd slipd backup verify /data/backups/slip-manual.tar
```

## Restore

1. Stop the service: `docker compose down`
2. Move aside the old data directory
3. Create a fresh empty data dir
4. Restore with a small Go helper or extract verified tar into place (`db/` + `objects/`)
5. Start: `docker compose up -d`

Restore refuses non-empty destinations.

## Rollback

```bash
docker compose down
# restore previous image tag or git revision
git checkout <previous-commit>
docker compose up -d --build
```

## Troubleshooting

| Symptom | Check |
|---------|-------|
| 401 on API | Token revoked/wrong; recreate token |
| Decrypt errors | Wrong encryption key on client |
| Unhealthy container | `docker compose logs`; disk full under data dir |
| Traefik 404 | Host label, proxy network attachment |
