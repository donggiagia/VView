//go:build !windows

package main

import "fmt"

func desk(string, string, []string) { fmt.Println("only on Windows") }
