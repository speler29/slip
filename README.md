# Slip

Personal encrypted remote clipboard and file-slip service.

Slip lets you push text, hidden secrets, and files from one machine and pull them on another — with **client-side encryption**. The server stores only ciphertext.

You create a **slip** (text, hidden, or file). Each slip gets an ascending number. Slips are never silently overwritten.

> **Warning:** If you lose your encryption key, stored content cannot be recovered.

## Quick start (client)

```bash
# Install (Linux) → /usr/local/bin/slip or ~/.local/bin/slip
./scripts/install-linux.sh

slip configure
slip -c "hello from this machine"
slip -l
slip -r
```

## Quick start (self-host)

```bash
git clone <repository>
cd slip
cp .env.example .env
docker compose up -d --build
docker compose exec slipd slipd token create --name workstation
```

Default API listen: `127.0.0.1:8080`.

## Architecture

```text
slip CLI  --HTTPS-->  slipd  -->  SQLite + encrypted objects
```

## Client install

- Linux: `scripts/install-linux.sh` → `~/.local/bin/slip` (or `/usr/local/bin/slip` with `--system`)
- Windows: `scripts/install-windows.ps1` → `%LOCALAPPDATA%\Programs\Slip\slip.exe`
- Config: `~/.config/slip/config.toml` / `%APPDATA%\Slip\config.toml` (mode `0600`)

```toml
server = "https://slip.io.speler29.nl"
device_token = "..."
encryption_key = "..."
```

## Examples

```bash
slip -c "string A"
printf '%s' "$PASSWORD" | slip -c -h
slip -u backup.tar.gz
slip -p 42
slip -p 42 --stdout          # hidden → stdout (explicit)
slip -r 2
slip -l --length 200
slip -s 41
slip -d 42 --yes
slip --help
```

Note: `-h` means **hidden**. Help is only `slip --help`.

## Encryption

All content is encrypted on the client with **XChaCha20-Poly1305** before upload. See [docs/encryption.md](docs/encryption.md).

## Backup

```bash
docker compose exec slipd slipd backup
./scripts/backup-server.sh
```

## Documentation

- [CLI](docs/cli.md)
- [API](docs/api.md)
- [Encryption](docs/encryption.md)
- [Self-hosting](docs/self-hosting.md)
- [Operations](docs/operations.md)

## License

MIT
