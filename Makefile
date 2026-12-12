.PHONY: run check
-include .env
export ADMIN_USERNAME ADMIN_PASSWORD

run:
	go run .
check:
	go test ./...
