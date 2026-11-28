
.PHONY: test-dbx
# run the dbx core unit tests and each adapter module's integration contract
test-dbx:
	go test ./dbx/...
	cd dbx/gorm && go test ./...
	cd dbx/sqlx && go test ./...

.PHONY: error-pb
# generate error proto
error-pb:
	protoc --go_out=paths=source_relative:. ./errorx/errorx.proto

.PHONY: optx-pb
# generate optx proto
optx-pb:
	protoc --go_out=paths=source_relative:. ./optx/optx.proto


.PHONY: pagination-pb
# generate pagination proto
pagination-pb:
	protoc --go_out=paths=source_relative:. ./dbx/pagination/pagination.proto
.PHONY: test-all test-race test-integration
test-all:
	python3 scripts/check_modules.py

test-race:
	python3 scripts/check_modules.py -race

test-integration:
	python3 scripts/check_modules.py -tags=integration


.PHONY: regenerate-fixtures benchmark-optimizations
regenerate-fixtures:
	python3 scripts/regenerate_fixtures.py

benchmark-optimizations:
	python3 scripts/benchmark_optimizations.py

.PHONY: vet-all
vet-all:
	python3 scripts/check_modules.py --vet
