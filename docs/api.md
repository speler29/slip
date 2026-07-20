# API

Base path: `/api/v1`

Authentication: `Authorization: Bearer <device-token>`

Unauthenticated:

- `GET /healthz`
- `GET /readyz`

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/slots/text` | Create text/hidden slot (JSON, base64 ciphertext) |
| POST | `/api/v1/slots/file` | Create file slot (multipart or raw body) |
| GET | `/api/v1/slots` | List (`limit`, `offset`) |
| GET | `/api/v1/slots/{slot}` | Metadata |
| GET | `/api/v1/slots/{slot}/content` | Ciphertext stream |
| GET | `/api/v1/slots/recent/{position}` | Nth newest slot metadata |
| DELETE | `/api/v1/slots/{slot}` | Delete |

## JSON errors

```json
{"error":"message"}
```

`X-Request-ID` is always set on responses.

## Text create body

```json
{
  "type": "text|hidden",
  "payload": "<base64 ciphertext>",
  "excerpt": "<base64 ciphertext optional>",
  "ciphertext_sha256": "<hex>",
  "envelope_version": 1
}
```

## File create

Multipart fields: `file`, `encrypted_filename`, `excerpt`, `ciphertext_sha256`, `ciphertext_size`, `envelope_version`.

Or raw body with headers:

- `X-Clippy-Encrypted-Filename`
- `X-Clippy-Excerpt`
- `X-Clippy-Ciphertext-SHA256`
- `X-Clippy-Envelope-Version`
