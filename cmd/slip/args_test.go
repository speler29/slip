package main

import (
	"errors"
	"testing"
)

func TestParseCopyText(t *testing.T) {
	opt, err := parseArgs([]string{"-c", "tekst"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Op != OpCopy || !opt.HasText || opt.TextArg != "tekst" {
		t.Fatalf("%+v", opt)
	}
}

func TestParseCopyNoText(t *testing.T) {
	opt, err := parseArgs([]string{"-c"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Op != OpCopy || opt.HasText {
		t.Fatalf("%+v", opt)
	}
}

func TestParseCopyHidden(t *testing.T) {
	opt, err := parseArgs([]string{"-c", "-h"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Op != OpCopy || !opt.Hidden || opt.HasText {
		t.Fatalf("hidden should not consume -h as text: %+v", opt)
	}
}

func TestHelpOnlyLong(t *testing.T) {
	opt, err := parseArgs([]string{"--help"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Op != OpHelp {
		t.Fatalf("%+v", opt)
	}
	// -h alone with copy is hidden, not help
	opt, err = parseArgs([]string{"-c", "-h"})
	if err != nil || !opt.Hidden || opt.Op != OpCopy {
		t.Fatalf("%+v %v", opt, err)
	}
}

func TestParseRecent(t *testing.T) {
	cases := []struct {
		args []string
		n    int
	}{
		{[]string{"-r"}, 1},
		{[]string{"-r", "2"}, 2},
		{[]string{"--recent"}, 1},
		{[]string{"--recent", "2"}, 2},
		{[]string{"--recent=2"}, 2},
	}
	for _, c := range cases {
		opt, err := parseArgs(c.args)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if opt.Op != OpRecent || opt.RecentN != c.n {
			t.Fatalf("%v => %+v", c.args, opt)
		}
	}
}

func TestParsePasteStdout(t *testing.T) {
	opt, err := parseArgs([]string{"-p", "42", "--stdout"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Op != OpPaste || opt.Slot != 42 || !opt.Stdout {
		t.Fatalf("%+v", opt)
	}
}

func TestConflictOps(t *testing.T) {
	_, err := parseArgs([]string{"-c", "x", "-l"})
	if !errors.Is(err, errConflict) {
		t.Fatalf("want conflict got %v", err)
	}
}

func TestAllFlags(t *testing.T) {
	checks := []struct {
		args []string
		op   Operation
	}{
		{[]string{"-u", "f.tar"}, OpUpload},
		{[]string{"--upload", "f.tar"}, OpUpload},
		{[]string{"-l"}, OpList},
		{[]string{"--list"}, OpList},
		{[]string{"-s", "1"}, OpShow},
		{[]string{"--show", "1"}, OpShow},
		{[]string{"-d", "1"}, OpDelete},
		{[]string{"--delete", "1"}, OpDelete},
		{[]string{"--copy", "hi"}, OpCopy},
		{[]string{"--paste", "3"}, OpPaste},
		{[]string{"configure"}, OpConfigure},
		{[]string{"doctor"}, OpDoctor},
		{[]string{"key", "generate"}, OpKeyGenerate},
		{[]string{"version"}, OpVersion},
	}
	for _, c := range checks {
		opt, err := parseArgs(c.args)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if opt.Op != c.op {
			t.Fatalf("%v => %v want %v", c.args, opt.Op, c.op)
		}
	}
}
