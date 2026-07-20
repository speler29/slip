package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Operation is a mutually exclusive CLI action.
type Operation int

const (
	OpNone Operation = iota
	OpCopy
	OpUpload
	OpPaste
	OpRecent
	OpList
	OpShow
	OpDelete
	OpConfigure
	OpDoctor
	OpKeyGenerate
	OpKeyExport
	OpKeyImport
	OpVersion
	OpHelp
)

type Options struct {
	Op       Operation
	Hidden   bool
	Yes      bool
	Stdout   bool
	Reveal   bool
	TextArg  string // for -c with argument
	HasText  bool   // -c was given an explicit text arg
	FilePath string
	Slot     int64
	RecentN  int
	ListLen  int
	Output   string
	KeyFile  string // for key import
}

var errConflict = errors.New("conflicting operations")

func parseArgs(args []string) (*Options, error) {
	opt := &Options{RecentN: 1, ListLen: 80}
	i := 0
	setOp := func(op Operation) error {
		if opt.Op != OpNone && opt.Op != op {
			return fmt.Errorf("%w: cannot combine multiple actions", errConflict)
		}
		opt.Op = op
		return nil
	}

	for i < len(args) {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			opt.Op = OpHelp
			return opt, nil
		case a == "--version" || a == "version":
			if a == "version" && opt.Op == OpNone {
				opt.Op = OpVersion
				i++
				continue
			}
			if a == "--version" {
				opt.Op = OpVersion
				return opt, nil
			}
			return nil, fmt.Errorf("unknown argument: %s", a)

		case a == "configure":
			if err := setOp(OpConfigure); err != nil {
				return nil, err
			}
		case a == "doctor":
			if err := setOp(OpDoctor); err != nil {
				return nil, err
			}
		case a == "key":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("key requires subcommand: generate|export|import")
			}
			i++
			switch args[i] {
			case "generate":
				if err := setOp(OpKeyGenerate); err != nil {
					return nil, err
				}
			case "export":
				if err := setOp(OpKeyExport); err != nil {
					return nil, err
				}
			case "import":
				if err := setOp(OpKeyImport); err != nil {
					return nil, err
				}
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					opt.KeyFile = args[i]
				}
			default:
				return nil, fmt.Errorf("unknown key subcommand: %s", args[i])
			}

		case a == "-c" || a == "--copy":
			if err := setOp(OpCopy); err != nil {
				return nil, err
			}
			// peek next: if not a flag, treat as text
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opt.TextArg = args[i]
				opt.HasText = true
			}

		case a == "-H" || a == "--hidden":
			opt.Hidden = true

		case a == "-u" || a == "--upload":
			if err := setOp(OpUpload); err != nil {
				return nil, err
			}
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, fmt.Errorf("%s requires a file path", a)
			}
			i++
			opt.FilePath = args[i]

		case a == "-p" || a == "--paste":
			if err := setOp(OpPaste); err != nil {
				return nil, err
			}
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, fmt.Errorf("%s requires a slot number", a)
			}
			i++
			n, err := strconv.ParseInt(args[i], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid slot: %s", args[i])
			}
			opt.Slot = n

		case a == "-r" || a == "--recent":
			if err := setOp(OpRecent); err != nil {
				return nil, err
			}
			opt.RecentN = 1
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil || n < 1 {
					return nil, fmt.Errorf("invalid recent position: %s", args[i])
				}
				opt.RecentN = n
			}

		case strings.HasPrefix(a, "--recent="):
			if err := setOp(OpRecent); err != nil {
				return nil, err
			}
			v := strings.TrimPrefix(a, "--recent=")
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid recent position: %s", v)
			}
			opt.RecentN = n

		case a == "-l" || a == "--list":
			if err := setOp(OpList); err != nil {
				return nil, err
			}

		case a == "--length":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("--length requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid length: %s", args[i])
			}
			opt.ListLen = n

		case strings.HasPrefix(a, "--length="):
			v := strings.TrimPrefix(a, "--length=")
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid length: %s", v)
			}
			opt.ListLen = n

		case a == "-s" || a == "--show":
			if err := setOp(OpShow); err != nil {
				return nil, err
			}
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, fmt.Errorf("%s requires a slot number", a)
			}
			i++
			n, err := strconv.ParseInt(args[i], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid slot: %s", args[i])
			}
			opt.Slot = n

		case a == "-d" || a == "--delete":
			if err := setOp(OpDelete); err != nil {
				return nil, err
			}
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, fmt.Errorf("%s requires a slot number", a)
			}
			i++
			n, err := strconv.ParseInt(args[i], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid slot: %s", args[i])
			}
			opt.Slot = n

		case a == "--yes" || a == "-y":
			opt.Yes = true
		case a == "--stdout":
			opt.Stdout = true
		case a == "--reveal":
			opt.Reveal = true
		case a == "--output" || a == "-o":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s requires a path", a)
			}
			i++
			opt.Output = args[i]
		case strings.HasPrefix(a, "--output="):
			opt.Output = strings.TrimPrefix(a, "--output=")

		default:
			return nil, fmt.Errorf("unknown argument: %s", a)
		}
		i++
	}

	if opt.Op == OpNone {
		return nil, fmt.Errorf("no operation specified (try --help)")
	}
	return opt, nil
}

func usage() string {
	return `clippy — personal encrypted remote clipboard

Usage:
  clippy -c ["text"]              Create text slot (stdin/interactive if no text)
  clippy -c -H                    Create hidden text slot
  clippy -u <file>                Upload file
  clippy -p <slot>                Paste/retrieve slot
  clippy -r [n]                   Paste nth most recent slot (default 1)
  clippy -l [--length N]          List slots
  clippy -s <slot> [--reveal]     Show slot metadata/content
  clippy -d <slot> [--yes]        Delete slot
  clippy configure                Interactive setup
  clippy doctor                   Diagnose configuration
  clippy key generate|export|import
  clippy version

Flags:
  -H, --hidden     Hidden text mode
  --stdout         Print hidden content to stdout (explicit)
  --yes            Skip confirmation prompts
  --output PATH    Download destination
  -h, --help       Show help
`
}
