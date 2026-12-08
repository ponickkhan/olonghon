.PHONY: review-demo review-demo-stop stripe-demo self-test stack-up stack-run stack-test stack-down
self-test:
	go run ./cmd/olonghon self-test

review-demo:
	python3 scripts/review_demo.py

review-demo-stop:
	python3 scripts/review_demo.py --stop

stripe-demo:
	python3 scripts/stripe_demo.py

stack-up:
	docker compose up -d --wait --wait-timeout 120

stack-run: stack-up
	go run ./cmd/olonghon-stack

stack-test: stack-up
	go vet ./...
	OLONGHON_TEST_DATABASE_URL='postgres://olonghon:local-demo@127.0.0.1:55432/olonghon?sslmode=disable' go test -race -count=1 ./...
	go run ./cmd/olonghon self-test
	node tests/ticket-preview.cjs
	python3 tests/clients.py
	python3 tests/http_actions.py
	python3 tests/mapped_http_actions.py
	python3 tests/stack.py

stack-down:
	docker compose down
