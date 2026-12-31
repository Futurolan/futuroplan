# FuturoPLAN. `make help` lists the targets.
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOLANGCI_VERSION := v2.16.0
TOOLS := $(CURDIR)/.tools/bin
GOLANGCI := $(TOOLS)/golangci-lint-$(GOLANGCI_VERSION)

.PHONY: help
help: ## Affiche cette aide
	@grep -hE '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | sed -E 's/:.*## /\t/' | expand -t 16

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	@touch $@

# The Go code embeds web/dist: it must exist, even empty.
web/dist:
	@mkdir -p $@ && touch $@/.gitkeep

$(GOLANGCI):
	GOBIN=$(TOOLS) GOFLAGS=-p=3 go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	mv $(TOOLS)/golangci-lint $@

.PHONY: dev
dev: web/node_modules web/dist ## Lance l'application avec rechargement, sur le port 8080
	./scripts/dev.sh

.PHONY: sim sim-image
sim-image:
	mkdir -p .tools/sim/data
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o .tools/sim/futuroplan-sim ./cmd/simulator
	docker build --quiet --tag futuroplan-sim:dev --file deploy/simulator.Dockerfile .tools/sim

sim: sim-image ## Lance le parc simulé (commandes : ./scripts/sim.sh, arrêt : ./scripts/sim.sh stop)
	docker compose -f deploy/compose.sim.yaml up --detach simulator
	./scripts/sim.sh status

# `make -j2 test` and `make -j2 lint` run the two halves in parallel.
.PHONY: test test-go test-web
test: test-go test-web ## Tests du backend et du frontend
test-go: web/dist
	go test -race ./...
test-web: web/node_modules
	cd web && npm test

.PHONY: lint lint-go lint-web
lint: lint-go lint-web ## Linters et vérification des types
lint-go: $(GOLANGCI) web/dist
	$(GOLANGCI) run ./...
lint-web: web/node_modules
	cd web && npm run lint

.PHONY: web e2e
web: web/node_modules ## Construit l'interface dans web/dist
	cd web && npm run build

e2e: web ## Tests dans Chromium et WebKit, au format téléphone
	go build -o .tools/futuroplan-e2e ./cmd/futuroplan
	cd web && npm run e2e

.PHONY: test-sim
test-sim: sim-image ## Vérifie le parc simulé avec de vrais pings, puis l'arrête
	./scripts/test-sim.sh

.PHONY: demo demo-stop test-states
demo: build sim ## Lance l'application sur le parc simulé, déjà remplie, sur le port 8090
	./scripts/demo.sh start $(VERSION)

demo-stop: ## Arrête la démonstration et le parc simulé, et efface ses données
	./scripts/demo.sh stop

.PHONY: trial trial-stop
trial: build sim-image ## Copie l'installation de ce PC et simule la présence de ses équipements, sur le port 8091
	./scripts/trial.sh start $(VERSION)

trial-stop: ## Arrête cette simulation et efface la copie
	./scripts/trial.sh stop

test-states: build sim-image web/node_modules ## Provoque de vraies pannes sur le parc simulé et vérifie la carte
	./scripts/test-states.sh $(VERSION)

.PHONY: test-load
test-load: build sim-image ## Charge l'application (1000 équipements, 30 pages) et la coupe brutalement, sur une installation à part
	./scripts/load-test.sh $(VERSION)

.PHONY: build archive test-offline
build: ## Construit l'image Docker
	docker build --build-arg VERSION=$(VERSION) -t futuroplan:$(VERSION) .

archive: build ## Construit l'archive d'installation hors ligne, dans dist/
	./scripts/archive.sh $(VERSION)

test-offline: archive web/node_modules ## Installe l'archive sans accès Internet et la teste
	./scripts/test-offline.sh $(VERSION)

.PHONY: test-compose
test-compose: build ## Installe l'image avec compose.yaml et .env, comme depuis GitHub, et la teste
	./scripts/test-compose.sh $(VERSION)
