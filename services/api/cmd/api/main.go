package main

import (
	"fmt"

	"github.com/STGime/booker/packages/brand"
)

func main() {
	b := brand.Get()
	fmt.Printf("%s API — not wired yet\n", b.Name)
}
