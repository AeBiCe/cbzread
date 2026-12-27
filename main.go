// Command cbzread is a small comic book reader.
//
// It runs as two processes. The first one, in parent.go, reads the settings and
// starts the second one in a sandbox. That is the actual reader, in reader.go:
// everything that handles comics or talks to servers is there. It can ask the
// first one for a few things that the sandbox does not allow; see link.go. One
// of them is to show the file picker, in picker.go, which is a third process
// with its own sandbox.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"cbzread/internal/config"
)

// roleMark tells the program which of the processes it is.
const (
	roleMark = "CBZREAD_ROLE"
	asReader = "reader"
	asPicker = "picker"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("cbzread: ")
	switch os.Getenv(roleMark) {
	case asReader:
		runReader()
		return
	case asPicker:
		runPicker()
		return
	}

	cfgPath, err := config.Path()
	if err != nil {
		log.Fatal(err)
	}
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), `Usage: cbzread [-no-sandbox] [file.cbz or folder]...

Without arguments, cbzread shows the folders and servers listed in
%s, for example:

  {
    "folders": ["~/Comics"],
    "servers": [{"name": "Kavita", "url": "https://..."}]
  }

`, cfgPath)
		flag.PrintDefaults()
	}
	noSandbox := flag.Bool("no-sandbox", false, "run without a sandbox, to find out whether that causes a problem")
	flag.Parse()
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	os.Exit(runParent(cfg, cfgPath, flag.Args(), !*noSandbox))
}
