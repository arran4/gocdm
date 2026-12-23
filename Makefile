PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
DATADIR ?= $(PREFIX)/share/gocdm
DOCDIR ?= $(PREFIX)/share/doc/gocdm
GO ?= go

.PHONY: build build-nopam install install-nopam install-data
build:
	$(GO) build -o build/gocdm ./cmd/gocdm

build-nopam:
	CGO_ENABLED=0 $(GO) build -tags=nopam -o build/gocdm-nopam ./cmd/gocdm

install: build install-data
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 build/gocdm "$(DESTDIR)$(BINDIR)/gocdm"

install-nopam: build-nopam install-data
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 build/gocdm-nopam "$(DESTDIR)$(BINDIR)/gocdm-nopam"

install-data:
	install -d "$(DESTDIR)$(DOCDIR)" "$(DESTDIR)$(DATADIR)/themes"
	install -m 0644 README.md license.txt profile.sh "$(DESTDIR)$(DOCDIR)/"
	install -m 0644 examples/gocdmrc "$(DESTDIR)$(DOCDIR)/gocdmrc.example"
	install -m 0644 themes/* "$(DESTDIR)$(DATADIR)/themes/"
