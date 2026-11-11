.PHONY: generate test lint build image k3d-up k3d-deploy k3d-crawl-now smoke
generate:
	sqlc generate
test:
	go test -race ./...
lint:
	golangci-lint run
build:
	CGO_ENABLED=0 go build -ldflags "-X main.version=$$(git rev-parse --short HEAD)" -o bin/gtj ./cmd/gtj
image:
	docker build -t gtj:dev .
k3d-up:
	k3d cluster create gtj --agents 1 || true
k3d-deploy: image
	k3d image import gtj:dev -c gtj
	kubectl apply -k deploy/overlays/local
	kubectl -n gtj rollout status deploy/api --timeout=180s
k3d-crawl-now:
	kubectl -n gtj create job --from=cronjob/crawl crawl-manual-$$(date +%s)
smoke:
	kubectl -n gtj port-forward svc/api 8080:80 >/dev/null 2>&1 & echo $$! > /tmp/gtj-pf.pid; sleep 3; \
	scripts/smoke.sh http://localhost:8080; status=$$?; kill $$(cat /tmp/gtj-pf.pid); exit $$status
