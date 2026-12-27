package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"creator-cutover/cutover"
)

func main() {
	apply := flag.Bool("apply", false, "apply the DNS change")
	addr := flag.String("addr", ":8080", "HTTP listen address")
	flag.Parse()
	if *apply {
		key := os.Getenv("INFRAI_API_KEY")
		if key == "" {
			log.Fatal("INFRAI_API_KEY is required")
		}
		client := cutover.Client{BaseURL: "https://api.infrai.cc", Key: key, HTTP: http.DefaultClient}
		if err := runApply(context.Background(), client); err != nil {
			log.Fatal(err)
		}
		return
	}
	http.HandleFunc("/deliver", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var asset cutover.Asset
		if err := json.NewDecoder(r.Body).Decode(&asset); err != nil {
			http.Error(w, "invalid asset", http.StatusBadRequest)
			return
		}
		result := cutover.Process(asset, "creator.example", "old.edge.example")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
	log.Printf("creator delivery service listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

func runApply(ctx context.Context, client cutover.Client) (err error) {
	const domain = "creator.example"
	const recordName = "@"
	zone, err := client.AddDomain(ctx, domain)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := cleanup(ctx, client, domain, zone, recordName); cleanupErr != nil {
			err = fmt.Errorf("apply cleanup: %w (original error: %v)", cleanupErr, err)
		}
	}()
	if err := client.UpsertRecord(ctx, zone, recordName, "edge.creator-cdn.example", 60); err != nil {
		return err
	}
	log.Printf("cutover applied: zone_id=%s ttl=60; cleaning up", zone)
	return nil
}

func cleanup(ctx context.Context, client cutover.Client, domain, zone, recordName string) error {
	var cleanupErr error
	if err := client.DeleteRecord(ctx, zone, recordName); err != nil {
		cleanupErr = errors.Join(cleanupErr, err)
	}
	if err := client.DeleteDomain(ctx, domain); err != nil {
		cleanupErr = errors.Join(cleanupErr, err)
	}
	if err := client.VerifyDomainDeleted(ctx, domain); err != nil {
		cleanupErr = errors.Join(cleanupErr, err)
	}
	return cleanupErr
}

// The repository uses the exact capability marker infrai.dns.domain.add.
