package main

import (
	"flag"
	"fmt"
	"os"
)

type options struct {
	appPath  string
	outPath  string
	title    string
	bgPath   string
	bg2xPath string
	signID   string
}

func main() {
	var opts options
	flag.StringVar(&opts.appPath, "app", "", "path to the .app bundle to package")
	flag.StringVar(&opts.outPath, "out", "", "path to the output .dmg file")
	flag.StringVar(&opts.title, "title", "Hearth", "DMG volume title")
	flag.StringVar(&opts.bgPath, "bg", "", "path to 1x PNG background image (660x400)")
	flag.StringVar(&opts.bg2xPath, "bg2x", "", "optional path to 2x PNG background image (1320x800) for HiDPI TIFF")
	flag.StringVar(&opts.signID, "sign", "", "optional macOS codesign identity for the DMG")
	flag.Parse()

	if opts.appPath == "" || opts.outPath == "" {
		fmt.Fprintln(os.Stderr, "builddmg: -app and -out are required")
		os.Exit(2)
	}
	if err := buildDMG(opts); err != nil {
		fmt.Fprintf(os.Stderr, "builddmg: %v\n", err)
		os.Exit(1)
	}
}
