# Repository Guidelines

Go 製の CLI。使い方は `README.md` にある。振る舞いの基準はテストとコードのコメントが持ち、`docs/design.md` にはそこに書けない方針と、採らなかった選択肢だけを置く。機能を足すか振る舞いを変える前に `docs/design.md` を読み、方針を変えたら同じ変更で直す。

## Conventions

- lint と format の正は golangci-lint（`.golangci.yml`）だけにする。エディタの診断・整形を正としない
- `go fix` は CI で走らせない。Go の版（`go.mod` の `go`）を上げたときに手元で `go fix ./...` を流し、差分を同じ PR に入れる
