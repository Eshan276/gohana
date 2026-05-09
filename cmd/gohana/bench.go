package main

import (
	"fmt"

	"gohana/bench/tpch"
)

func runBench(scale float64, pgConn string) {
	if err := tpch.Run(scale, pgConn); err != nil {
		fmt.Println("bench failed:", err)
	}
}
