SHELL=/bin/bash

EXES = go-buildadmin

all: $(EXES)

go-buildadmin:
	@echo "building $@ ..."
	$(MAKE) -s -f make.inc s=static

clean:
	rm -f $(EXES)

