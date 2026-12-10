// Command scaffold creates a new entity package in the domain layout and
// registers its routes: make scaffold DOMAIN=quality ENTITY=widget
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	domain := flag.String("domain", "", "business domain, e.g. quality")
	entity := flag.String("entity", "", "entity name, e.g. widget")
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	files, err := Generate(*root, *domain, *entity)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, f := range files {
		fmt.Println(f)
	}
	fmt.Println("next: add a migration for its table, replace the placeholder SQL, run make swagger")
}
