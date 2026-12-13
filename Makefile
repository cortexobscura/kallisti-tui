.PHONY: check
check:
	git diff --check
	git diff --cached --check
	test -s README.md && test -s DESIGN.md
	grep -Fq '](DESIGN.md)' README.md
