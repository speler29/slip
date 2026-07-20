# CLI reference

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Error (message on stderr) |

## stdout / stderr

- Status messages go to **stderr**.
- `clippy -p` for normal text writes **only raw content** to stdout (no trailing newline added).
- Hidden content is **never** printed unless `--stdout` or confirmed `--reveal`.

## Commands

### Copy text

```bash
clippy -c "string"
clippy --copy "string"
cat file | clippy -c
clippy -c          # interactive if stdin is a TTY
```

### Hidden text

```bash
clippy -c -H
printf '%s' "$SECRET" | clippy -c -H
```

Prompts `Hidden value:` without echo when interactive.

### Upload

```bash
clippy -u path/to/file
clippy --upload path/to/file
```

### Paste / recent

```bash
clippy -p 42
clippy -p 42 --stdout          # hidden only
clippy -p 43 --yes             # file download without prompt
clippy -p 43 --output ~/Downloads
clippy -r
clippy -r 2
clippy --recent=2
```

### List / show / delete

```bash
clippy -l
clippy -l --length 200
clippy -s 41
clippy -s 42 --reveal
clippy -d 42
clippy -d 42 --yes
```

### Config & keys

```bash
clippy configure
clippy doctor
clippy key generate
clippy key export
clippy key import [file]
clippy version
```

## Scripting examples

```bash
# Copy command output into a slot
docker compose config | clippy -c

# Retrieve without trailing newline issues
VALUE=$(clippy -p 41)
printf '%s' "$VALUE" | some-tool

# Hidden into clipboard only
clippy -p 42
```

## Conflicting operations

Combining actions (e.g. `-c` and `-l`) fails with a clear error.
