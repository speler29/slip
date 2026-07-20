# Clippy

Personal encrypted remote clipboard and file-slot service.

Clippy lets you push text, hidden secrets, and files from one machine and pull them on another — with **client-side encryption**. The server stores only ciphertext.

> **Warning:** If you lose your encryption key, stored content cannot be recovered.  
> **Note:** “Clippy” is also associated with Microsoft’s Office assistant. Consider a unique name before a wide public release.

## Quick start (client)

```bash
# Install (Linux)
./scripts/install-linux.sh

clippy configure
clippy -c "hello from this machine"
clippy -l
clippy -r
```

## Quick start (self-host)

```bash
git clone <repository>
cd clippy
cp .env.example .env
docker compose up -d --build
docker compose exec clippyd clippyd token create --name workstation
```

Default API listen: `127.0.0.1:8080`.

## Architecture

```text
clippy CLI  --HTTPS-->  clippyd  -->  SQLite + encrypted objects
```

- Go CLI for Linux and Windows
- Go API server (`clippyd`)
- Monotonic slots for text / hidden / file
- Device bearer tokens (hashed at rest)
- Shared client-side encryption key per installation

## Client install

- Linux: `scripts/install-linux.sh` → `~/.local/bin/clippy`
- Windows: `scripts/install-windows.ps1` → `%LOCALAPPDATA%\Programs\Clippy\clippy.exe`
- Or build: `go build -o clippy ./cmd/clippy`

Config path:

- Linux: `~/.config/clippy/config.toml` (mode `0600`)
- Windows: `%APPDATA%\clippy\config.toml`

```toml
server = "https://clippy.io.speler29.nl"
device_token = "..."
encryption_key = "..."
```

## First device token

```bash
docker compose exec clippyd clippyd token create --name laptop
```

The plaintext token is shown **once**. Then run `clippy configure` on the client.

For a second device, create another token and **import the same encryption key** (`clippy key export` / `clippy key import`).

## Examples

```bash
clippy -c "string A"                 # text slot
printf '%s' "$PASSWORD" | clippy -c -H
clippy -u backup.tar.gz
clippy -p 42                         # paste text to stdout
clippy -p 42 --stdout                # hidden → stdout (explicit)
clippy -r 2                          # second most recent
clippy -l --length 200
clippy -s 41
clippy -d 42 --yes
```

## Encryption model

All content is encrypted on the client with **XChaCha20-Poly1305** before upload. Files use a chunked AEAD format. The server never receives the encryption key and cannot decrypt payloads, excerpts, filenames, or plaintext hashes.

See [docs/encryption.md](docs/encryption.md).

## Backup

```bash
docker compose exec clippyd clippyd backup
docker compose exec clippyd clippyd backup verify /data/backups/clippy-….tar
./scripts/backup-server.sh
```

## Update

```bash
git pull
docker compose up -d --build
```

## Remove

```bash
docker compose down
# data remains in CLIPPY_DATA_DIR until you delete it deliberately
```

## Limits (defaults)

| Setting | Default |
|---------|---------|
| Max text | 1 MiB |
| Max file | 100 MiB |
| Max slots | 1000 |
| Retention | 30 days (`0` = never auto-expire) |

## Documentation

- [CLI](docs/cli.md)
- [API](docs/api.md)
- [Encryption](docs/encryption.md)
- [Self-hosting](docs/self-hosting.md)
- [Operations](docs/operations.md)

## License

MIT
