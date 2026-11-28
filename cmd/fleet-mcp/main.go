package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func main() {
	var serverURL, token string
	flag.StringVar(&serverURL, "server", envOr("FLEET_SERVER", "http://127.0.0.1:8080"), "Central Fleet server URL")
	flag.StringVar(&token, "token", os.Getenv("FLEET_TOKEN"), "Fleet API key token")
	flag.Parse()

	if token == "" {
		fmt.Fprintln(os.Stderr, "fleet-mcp: --token or FLEET_TOKEN is required")
		os.Exit(1)
	}

	endpoint := strings.TrimRight(serverURL, "/") + "/mcp"
	client := &http.Client{Timeout: 90 * time.Second}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(line))
		if err != nil {
			fmt.Fprintf(os.Stderr, "fleet-mcp request build error: %v\n", err)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := client.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fleet-mcp upstream error: %v\n", err)
			continue
		}
		respBody, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "fleet-mcp read error: %v\n", err)
			continue
		}
		if resp.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(respBody)) == 0 {
			continue
		}
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "fleet-mcp HTTP %d: %s\n", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
		_, _ = os.Stdout.Write(append(bytes.TrimSpace(respBody), '\n'))
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "fleet-mcp stdin error: %v\n", err)
		os.Exit(1)
	}
}
