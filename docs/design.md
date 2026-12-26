# 設計の基準

rpo の振る舞いを変えるときに守る基準と、採らなかった選択肢。

## 出力と終了コード

- stdout には結果（パス・一覧・設定の報告）だけを出す。git の出力と進捗は stderr に送る。`cd "$(rpo get ...)"` と `dir=$(rpo get)` がパスだけを受け取るため
- 引数を渡したコマンドは対話しない。選ぶ画面を開くのは引数なしの `get` だけで、stdin と stderr が端末のときに限る。画面は `/dev/tty` に描く
- `create` で設定の適用が失敗しても、clone のパスは stdout に出してから失敗を返す。clone はできているので、`cd "$(rpo create ...)"` がそこへ移れるように
- git が失敗したときは git の終了コードを返す。選ぶ画面の中止は 130（fzf と同じ）を返し、呼び出し側が fzf と同じ扱いをできるようにする
- `-h` / `--help` は同じ行の他の引数より優先する。空文字列も 1 つの引数として数える（`get '' x` を `get x` として扱わない）

## 置き場所

- `<root>/<host>/<path>`。Azure DevOps の `_git` は置き場所に含めない。ssh の `ssh.dev.azure.com:v3/...` は https と同じ場所に置く
- clone があるかは `<dir>/.git` の有無で決める。中断した clone はディレクトリだけが残るので、ディレクトリの有無では判定しない
- spec から作る置き場所が root の外に出ないよう、host の区切り文字と、パスの空の要素・`.`・`..` を拒否する
- clone URL の scheme は https・http・ssh・git に限り、git の remote helper（`ext::` など `::` を含む形）は拒否する。`git clone` には `--` を付ける
- host は小文字にそろえる。owner 以下は大文字小文字を保ち、既存の clone は大文字小文字だけが違うディレクトリでも同じリポジトリとみなす（`Location.Find`）。owner 以下まで小文字にすると既存の clone の置き場所が変わるため。macOS と Linux で `get` と `remote --missing` の答えをそろえるために、こうしている
- 空白などを含む名前は、spec のどの形でもエスケープを戻して置く（`My%20Project` は `My Project`）。ghq と同じで、https・ssh・scp 形式・`<host>/<path>` のどれで渡しても同じ場所になる
- `<host>/<path>` と `<owner>/<repo>` の形は、clone URL を作るときに各要素をエスケープし直す。エスケープとして読めない `%` は名前の一部として扱う（ghq はエラーにする）。`remote` はエスケープを戻した名前を出し、それを `get` に渡せるようにするため。`%20` のような並びを文字どおり含む名前だけは、この形では渡せない
- Azure DevOps の旧 URL（`<org>.visualstudio.com/[DefaultCollection/]<project>/_git/<repo>`）は `dev.azure.com/<org>/<project>/<repo>` に置く
- project を省いた `dev.azure.com/<org>/_git/<repo>`（旧 URL も同じ）は、project 名がリポジトリ名と同じものとして `dev.azure.com/<org>/<repo>/<repo>` に置く。`remote` は project を含めて一覧するので、置き場所をそれとそろえる
- `remote` が出す `dev.azure.com/<org>/<project>/<repo>` は、`get` がそのまま受け取れる形にする（`_git` を補って clone URL にする）

## リモートの一覧

- GitHub は `affiliation=owner`（自分が所有するリポジトリだけ）。archived とフォークは既定で除き、`--all` で含める
- Azure DevOps は org を az の既定値に解決させ、rpo は az の設定ファイルを読まない。既定の project は使わず、org の全 project を列挙する。az には `--detect false` を渡す。渡さないと、作業ディレクトリの git remote から org が選ばれる
- 置き場所はサービスが返した clone URL から決め、名前から組み立てない
- 「未 clone」は、毎回ファイルシステムで判定する。キャッシュしない
- 一覧のキャッシュ（`$XDG_CACHE_HOME/rpo/remote.json`）は選ぶ画面を先に開くためだけに使う。`remote` は毎回取り直す。取得に失敗した source のキャッシュは上書きしない
- 選ぶ画面はキャッシュのうち今回取り直す source の分だけを出す。取り直さない source（az を外した後の Azure など）は、古い項目を置き換えるものが届かないため

複数の Azure DevOps org を扱うことになったら、そのときに設定ファイルで org の一覧を持てるようにする。それまでは設定ファイルを持たない。

## GitHub 側の設定

- ruleset は名前（`main`）で探して PUT で丸ごと置き換える。必須のチェックなど、リポジトリ固有の規則は別の ruleset に置く
- ruleset の `bypass_actors` は空にする。agent は人と同じ token で動くので、admin の bypass は agent の bypass にもなる
- 承認数は 0。1 人で使うリポジトリでは自分の PR を承認できないため。守るのは「変更が PR で入ること」
- private のリポジトリでは ruleset と secret scanning を送らず、報告にそう書いて終了コード 0 を返す。GitHub Free では private に効かないため。判定はリポジトリの `private` で行い、プラン名は読まない。有料プランにしたら、`github.Skipped` から ruleset を外す
- 設定はまとまりごとに別のリクエストで送り、1 つが拒否されても残りを送る
- `create` の後に clone や設定が失敗しても、作ったリポジトリは消さない
- `create` の名前は GitHub がそのまま使う文字（英数字・`.`・`-`・`_`）に限る。GitHub は他の文字を書き換えるので、事前に確かめた置き場所と実際の置き場所がずれるため。GitHub が返した名前でも置き場所を確かめ直す
- API の path に入る owner と repo（`setup` の引数と origin から読んだもの）は同じ文字に限り、`.`・`..` を拒否する
- `setup` の対象は `origin` から決める。gh の「現在のリポジトリ」は fork の clone では upstream を指し、bypass の無い ruleset が upstream に入るため
- token を使う書込は gh コマンドを通らないので、gh のコマンド文字列で書いた Claude Code の permission と hook に掛からない。使う側で `rpo setup` と `rpo create` を確認の対象にする

## 選ぶ画面

- 絞り込みとカーソル・複数選択の状態（`selector.State`）は画面から分け、単体テストする。画面そのものは自動テストしない
- 絞り込みは host を除いたパスに対して行う。全ての項目が同じ host で始まるので、host を含めると短い入力がほぼ全てに当たる
- 一覧の更新が届いても、カーソルは同じ項目に留め、残っている項目の選択は保つ

## テスト

- git と az は PATH に置いたスタブで置き換え、呼ばれた引数を照合する
- GitHub API は `githubtest` のサーバーに向け、リクエストを照合する

## 採らなかった選択肢

- ghq の import: 全てのファイルが `package main` で import できない。借りたのは URL の正規化と置き場所の安全確認の考え方だけで、コードは写していない
- gh・az を使わない認証: token の取得と保存を自前で持つことになる
- `rpo pick` のような選ぶ専用のサブコマンド: `get` と同じことをする入口が 2 つになる。ローカルの clone を選ぶ画面も持つことになったら、`pick [--local|--missing]` にまとめる
