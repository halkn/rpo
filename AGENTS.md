# Repository Guidelines

Go 製の CLI。使い方は `README.md`、設計の基準は `docs/design.md` にある。振る舞いを変える前に `docs/design.md` を読み、基準を変えたら同じ変更で直す。

## Verification

```sh
go test ./...
golangci-lint fmt ./...
golangci-lint run ./...   # 手元は新しい版でよい。CI の版は .golangci-lint-version
```

## Conventions

- CLI のメッセージは英語、ドキュメントは日本語
- lint と format の正は golangci-lint（`.golangci.yml`）だけにする。エディタの診断・整形を正としない
- golangci-lint は `go tool` で入れない（公式が binary を推奨）。CI の版を上げるときは `.golangci-lint-version` だけを変える
- `go fix` は CI で走らせない。Go の版（`go.mod` の `go`）を上げたときに手元で `go fix ./...` を流し、差分を同じ PR に入れる
- それ以外の開発ツールは `tools.mod` に `go get -modfile=tools.mod -tool <module>@<version>` で足す。`go.mod` には入れない（本体の依存の版をツールの都合で動かさないため）
- commit: 小文字の conventional prefix（`feat:` `fix:` `docs:` など）と短い英語の要約
