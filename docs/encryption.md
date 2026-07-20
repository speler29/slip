# Encryption

## Threat model

**Trusted:** client devices that share the encryption key.  
**Untrusted:** the Clippy server operator, network observers, stolen disk images of `/data`.

The server authenticates devices and stores opaque ciphertext. It must not be able to decrypt content.

## What the server sees

- Slot number, type (`text` / `hidden` / `file`)
- Ciphertext bytes and SHA-256 of ciphertext
- Ciphertext size, timestamps, expiry
- Device id that created the slot

## What the server does **not** see

- Encryption key
- Plaintext text / secrets / files
- Filenames, excerpts, plaintext hashes (all encrypted client-side)

## Algorithms

- Key: 256-bit random, URL-safe base64 in config
- Text / metadata: **XChaCha20-Poly1305** (envelope v1)
  - Layout: `version(1) || nonce(24) || ciphertext+tag`
  - Associated data binds envelope version and slot type
- Files: chunked AEAD (`CLIPFILE` magic, format v1)
  - Per-chunk random nonce
  - Streaming encrypt/decrypt via temp files + atomic rename

## Key handling

```bash
clippy key generate
clippy key export
clippy key import
```

Config file mode `0600` on Unix.

**Lost encryption key = stored content is unrecoverable.**

## Metadata leakage

Even with encryption, observers learn approximate sizes, timing, and slot types. Hidden slots omit excerpts. Do not put secrets in slot type names or HTTP paths (paths only use numbers).
