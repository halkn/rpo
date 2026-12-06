# Repository Guidelines

Go 製の CLI。使い方は `README.md`、設計の基準は `docs/design.md` にある。振る舞いを変える前に `docs/design.md` を読み、基準を変えたら同じ変更で直す。

## Verification

```sh
go test ./...
./bin/golangci-lint fmt ./...
./bin/golangci-lint run ./...   # 入れ方は README の「開発」
```

## Conventions

- CLI のメッセージは英語、ドキュメントは日本語
- lint と format の正は golangci-lint（`.golangci.yml`）だけにする。手元も CI と同じ版（`.golangci-lint-version`）を `./bin` に入れて使い、PATH の golangci-lint やエディタの診断・整形を正としない
- golangci-lint は `go tool` で入れない（公式が binary を推奨）。版を上げるときは `.golangci-lint-version` を変え、`./bin` に入れ直す
- `go fix` は CI で走らせない。Go の版（`go.mod` の `go`）を上げたときに手元で `go fix ./...` を流し、差分を同じ PR に入れる
- それ以外の開発ツールは `tools.mod` に `go get -modfile=tools.mod -tool <module>@<version>` で足す。`go.mod` には入れない（本体の依存の版をツールの都合で動かさないため）
- commit: 小文字の conventional prefix（`feat:` `fix:` `docs:` など）と短い英語の要約
