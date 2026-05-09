package main

import (
	"fmt"
	"os"

	"gohana/internal/wire"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: wireclient <addr> <sql>")
		os.Exit(2)
	}
	c, err := wire.Dial(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer c.Close()
	r, err := c.Query(os.Args[2])
	if err != nil {
		panic(err)
	}
	fmt.Print(r)
}
