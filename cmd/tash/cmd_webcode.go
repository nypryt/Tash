package main

import (
	"flag"
	"fmt"
	"os"
)

func netWebcode(args []string) int {
	fs := flag.NewFlagSet("tash net webcode", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net webcode [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nPrints your login code for the Tash website. It does not reveal your network")
		fmt.Fprintln(os.Stderr, "key, but anyone with the code can use your website account. Keep it private.")
	}
	cfgPath := fs.String("config", "", "config file to read")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	fmt.Println(webCode(key))
	return 0
}
