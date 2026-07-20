# API

Base path: `/api/v1`

Authentication: `Authorization: Bearer <device-token>`

Unauthenticated:

- `GET /healthz`
- `GET /readyz`

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/slips/text` | Create text/hidden slip |
| POST | `/api/v1/slips/file` | Create file slip |
| GET | `/api/v1/slips` | List (`limit`, `offset`) |
| GET | `/api/v1/slips/{n}` | Metadata |
| GET | `/api/v1/slips/{n}/content` | Ciphertext stream |
| GET | `/api/v1/slips/recent/{position}` | Nth newest slip metadata |
| DELETE | `/api/v1/slips/{n}` | Delete |

## JSON errors

```json
{"error":"message"}
```

`X-Request-ID` is always set on responses. Metadata uses `"slip": <number>`.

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

- `X-Slip-Encrypted-Filename`
- `X-Slip-Excerpt`
- `X-Slip-Ciphertext-SHA256`
- `X-Slip-Envelope-Version`
