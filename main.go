package main

import (
	"flag"
	"log"
)

func main() {
	var folder string
	var email string

	flag.StringVar(&folder, "add", "", "add a new folder to scan for Git repositories")
	flag.StringVar(&email, "email", "your@email.com", "the email to scan")
	flag.Parse()

	if folder != "" {
		if err := scan(folder); err != nil {
			log.Fatal(err)
		}
		return
	}

	if err := stats(email); err != nil {
		log.Fatal(err)
	}
}
