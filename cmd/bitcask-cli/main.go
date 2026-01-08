package main

import (
	"bitcask"
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	db, err := bitcask.Open("./bitcask-data")
	if err != nil {
		fmt.Printf("Error opening database: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	fmt.Println("Bitcask CLI. Type 'help' for commands.")
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}

		cmd := parts[0]
		switch cmd {
		case "put":
			if len(parts) != 3 {
				fmt.Println("Usage: put <key> <value>")
				continue
			}
			err := db.Put([]byte(parts[1]), []byte(parts[2]))
			if err != nil {
				fmt.Printf("Error: %v\n", err)
			} else {
				fmt.Println("OK")
			}
		case "get":
			if len(parts) != 2 {
				fmt.Println("Usage: get <key>")
				continue
			}
			val, err := db.Get([]byte(parts[1]))
			if err != nil {
				fmt.Printf("Error: %v\n", err)
			} else {
				fmt.Printf("%s\n", string(val))
			}
		case "delete":
			if len(parts) != 2 {
				fmt.Println("Usage: delete <key>")
				continue
			}
			err := db.Delete([]byte(parts[1]))
			if err != nil {
				fmt.Printf("Error: %v\n", err)
			} else {
				fmt.Println("OK")
			}
		case "list":
			keys := db.ListKeys()
			fmt.Println("Keys:")
			for _, k := range keys {
				fmt.Println(k)
			}
		case "help":
			fmt.Println("Commands: put, get, delete, list, exit")
		case "exit", "quit":
			return
		default:
			fmt.Println("Unknown command")
		}
	}
}
