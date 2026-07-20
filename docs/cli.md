# CLI reference

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Error (message on stderr) |

## stdout / stderr

- Status messages go to **stderr**.
- `slip -p` for normal text writes **only raw content** to stdout (no trailing newline added).
- Hidden content is **never** printed unless `--stdout` or confirmed `--reveal`.

## Commands

### Copy text

```bash
slip -c "string"
slip --copy "string"
cat file | slip -c
slip -c          # interactive if stdin is a TTY
```

### Hidden text

```bash
slip -c -h
slip --copy --hidden
printf '%s' "$SECRET" | slip -c -h
```

`-h` is **hidden**, not help. Help is only `slip --help`.

### Upload

```bash
slip -u path/to/file
slip --upload path/to/file
```

### Paste / recent

```bash
slip -p 42
slip -p 42 --stdout
slip -p 43 --yes
slip -p 43 --output ~/Downloads
slip -r
slip -r 2
slip --recent=2
```

### List / show / delete

```bash
slip -l
slip -l --length 200
slip -s 41
slip -s 42 --reveal
slip -d 42
slip -d 42 --yes
```

### Config & keys

```bash
slip configure
slip doctor
slip key generate
slip key export
slip key import [file]
slip version
slip --help
```
