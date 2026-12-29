EDITOR_DIR := editors/vscode
CODE ?= code
CURSOR ?= cursor
VSIX = $(EDITOR_DIR)/trellis-vscode-$(shell node -p 'require("./$(EDITOR_DIR)/package.json").version').vsix

.PHONY: build extension-dev extension extension-install extension-install-cursor
build:
	go build -o ./trellis ./cmd/trellis

$(EDITOR_DIR)/node_modules/.trellis-installed: $(EDITOR_DIR)/package-lock.json $(EDITOR_DIR)/package.json
	cd $(EDITOR_DIR) && npm ci
	touch $@

extension-dev: build $(EDITOR_DIR)/node_modules/.trellis-installed
	cd $(EDITOR_DIR) && npm run check && npm run bundle

extension: $(EDITOR_DIR)/node_modules/.trellis-installed
	cd $(EDITOR_DIR) && npm run check && npm exec --yes --package=@vscode/vsce@3.6.2 -- vsce package --no-dependencies

extension-install: extension
	$(CODE) --install-extension $(VSIX) --force

extension-install-cursor: extension
	$(CURSOR) --install-extension $(VSIX) --force

.PHONY: extension-test
extension-test: extension-dev
	TRELLIS_DEV_BINARY="$(CURDIR)/trellis" $(CODE) --disable-extensions \
		--user-data-dir="$(CURDIR)/dist/extension-test" \
		--extensionDevelopmentPath="$(CURDIR)/$(EDITOR_DIR)" \
		--extensionTestsPath="$(CURDIR)/$(EDITOR_DIR)/test/smoke.js" "$(CURDIR)"
