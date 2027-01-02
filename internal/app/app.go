// Package app is the program around the window: its processes, and what they may do.
//
// cbzread runs as two processes. The first one, in parent.go, reads the settings and
// starts the second one in a sandbox. That is the actual reader, in reader.go:
// everything that handles comics or talks to servers is there. It can ask the
// first one for a few things that the sandbox does not allow; see link.go. Some
// of them have processes of their own, each in its own sandbox: the file picker,
// in picker.go, and the form to add a server, in server.go, with a third one that
// tries the server's address.
package app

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
	asForm   = "form"
	asProbe  = "probe"
)

// Main runs the program, in whichever of its roles this process has.
func Main() {
	log.SetFlags(0)
	log.SetPrefix("cbzread: ")
	switch os.Getenv(roleMark) {
	case asReader:
		runReader()
		return
	case asPicker:
		runPicker()
		return
	case asForm:
		runForm()
		return
	case asProbe:
		runProbe()
		return
	}

	cfgPath, err := config.Path()
	if err != nil {
		log.Fatal(err)
	}
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), `Usage: cbzread [-no-sandbox] [file.cbz or folder]...

Without arguments, cbzread shows the folders and servers that you added in the
program, and those in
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
	os.Exit(runParent(cfgPath, flag.Args(), !*noSandbox))
}
