# 実装済み機能と現在の進捗

2026-12-05: `database.table()` にINNER／LEFT JOIN、複数のON条件、型付きの結果取得を追加した。結合結果を集計・ページングし、現在のtransactionに参加する。[汎用JOIN](ORM.md#table-joins)

2026-12-05: `cursorPage` が明示的にJOINしたbelongs-to列の順序に対応した。LEFT JOINで関連先がない行もページングし、関連クラスは `with()` で取得する。[cursorページング](ORM.md#cursor-pagination)

2026-12-05: `cursorPage` でルートEntityの複数列に昇順・降順を指定できるようにした。主キーで同順位を整列し、すべての境界値を使って続きを取得する。[cursorページング](ORM.md#cursor-pagination)

2026-12-04: `cursorPage` がルートEntityの文字列・整数・日時列の順序に対応した。同値は主キーで並べ、NULLは末尾に配置する。従来の主キーcursorも利用できる。[cursorページング](ORM.md#cursor-pagination)

2026-12-04: `sumBy`／`minBy`／`maxBy`／`avgBy` に整数キー用の `ByInt`／`ByUint` を追加した。外部キーなどでグループを作り、合計や平均の順にページングできる。[整数キー別の集計](ORM.md#aggregates-by-integer-key)

2026-12-04: `countByInt` と `countByUint` を追加した。符号付き整数や外部キーなどの符号なし整数ごとに件数を集計し、キーの精度とNULLを維持する。[整数キー別の件数](ORM.md#grouped-integer-counts)

2026-12-04: 数値列の `avg` と、文字列キーごとの `avgBy` を追加した。小数を `float64` で返し、値のない平均はNULLで表す。`avgBy` は集計結果の順序指定とページングに対応する。[平均集計](ORM.md#averages)

2026-12-03: `orderByAggregate("asc" | "desc")` を追加した。`sumBy`／`minBy`／`maxBy` の結果を集計値で整列してからページングし、同値はキー順で返す。[グループ別整数集計](ORM.md#grouped-signed-integer-aggregates)

2026-12-03: 文字列キー別の符号付き整数 `sumBy`／`minBy`／`maxBy` を追加した。NULLのキー、全NULLの値、0、int64精度を維持し、範囲外はエラーにする。SQLite・PostgreSQL・MariaDBの統合テスト、楽観ロック、GORM・コード生成の回帰テストを確認した。[グループ別整数集計](ORM.md#grouped-signed-integer-aggregates)

2026-12-03: 型付きDTOへ明示的にJOINしたbelongs-to関連の列を追加できるようにした。`teamName=team.name/string` のように項目名と型を宣言し、SQL実行前にJOINパスと関連列の型を照合する。LEFT JOIN先がない場合はnullを返し、同名の親列と関連列は固定SQL aliasで区別する。[関連列の部分取得](ORM.md#named-projections)

2026-12-03: `make entity --projection` で一覧・レポート用の型付きDTOとページ取得メソッドを生成する。宣言した親Entityの列だけをSELECTし、JSONも同じフィールドに限定する。関連先条件・JOIN・順序・transactionは既存のQuery Builderと共通。NULL・ゼロ値・int64の精度を維持する。[型付き部分取得](ORM.md#named-projections)

2026-12-03: 生成Repositoryに多対多の追加・解除・一括置換を追加した。親の条件と対象IDを確認し、トランザクションを自動で開始、または実行中の自動／手動トランザクションに参加する。途中失敗からのrollback、同じ親への並行置換、取得済みEntityと既存リンクの扱いを定義した。[多対多の更新](ORM.md#many-to-many-link-updates)

2026-12-03: `make entity --many-to-many` で中間テーブルを使う関連を宣言し、`with()` による型付きコレクション取得と `whereHas`／関連存在条件に対応した。逆方向、複数段の関連、現在のtransactionを使える。関連行が複数でも親の件数とページングを維持し、親の保存では関連や中間テーブルを更新しない。[多対多の読み込み](ORM.md#many-to-many-relation-reads)

2026-12-03: Entity Queryへ符号付き整数列の `sum(field)`／`min(field)`／`max(field)` を追加した。sumはint64で空／全NULLを0とし、min/maxはNullable<int64>またはnullで存在する0と区別する。浮動小数点を経由せず、範囲外の結果はエラーにする。既存WHERE／OR／JOIN／関連先条件、現在のtransactionと取消、with指定の検証を維持し、部分的なEntity復元を行わない。列名・型・集計名・未対応オプションをSQL実行前に検証する。unsigned／float／decimal／平均／グループ別数値集計は今後の作業。[整数集計](ORM.md#signed-integer-aggregates)・[検証範囲](tests/TEST_MATRIX.md)

2026-12-03: 文字列countByへ `havingCount`／`orHavingCount` と `orderByCount` を追加した。件数比較をbindし、AND優先順位とOR分岐を保持して行のWHERE制約から分離する。件数順とNULL／キーによる同順位整列の後にグループをページングし、共有ノード／パラメーター上限を維持する。通常のEntity取得／スカラーcount／cursorや条件callbackへの誤用はSQL実行前に拒否する。v0.4.10／v0.4.12／v0.4.13のSQLite、専用ローカルPostgreSQL 14.24／MariaDB 10.6.23両affected-row設定でSourceアプリのnative race、GORM全体race、既存CRUD／楽観ロック、生成カバレッジ92.6%（基準85%）、17バイナリ/GORMの到達可能脆弱性ゲートと関連self-testが通過した。Dockerが応答せずMySQL 8.4／コンテナーのDB行列は今回未実行。coreは未変更で全体suite・リモートCI・ブラウザーも今回未実行。[集計条件と件数順](ORM.md#grouped-text-counts)・[検証](tests/TEST_MATRIX.md)

2026-11-29: Entity Queryへ文字列別の `countBy(field, limit, offset)` を追加した。NULL／空文字を区別した型付きキーと件数DTOを返し、NULL先頭の値順とグループ単位のページングを提供する。OR／JOIN／whereHas、with指定の検証、既存ORM制約・現在のtransaction／rollback／キャンセルを維持し、Entity復元と分離する。文字列以外の列・不正な式／順序・native query上書きを拒否し、返却キーはUTF-8・16KiBまでに制限する。集計結果の固定aliasを命名規則から独立させ、既存スカラーcountのaliasも補強した。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定で生成アプリのnative race、GORM全体race、既存CRUD／楽観ロック、生成カバレッジ92.6%（基準85%）、17バイナリ/GORMの依存ゲートと関連self-testが通過した。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[文字列別の件数](ORM.md#grouped-text-counts)・[検証](tests/TEST_MATRIX.md)

2026-11-28: Entity Queryへ `countDistinct(field)`／`countNotNull(field)` を追加した。NULLを除いた異なる値の数／非NULL行数をint64で返し、空文字・0・false・空byte列をNULLと区別する。スカラー集計をEntity復元と分け、既存条件／OR・JOIN／whereHas・with指定の検証・現在のtransactionとrollback／キャンセルを維持する。列名は既存の許可リストから引用し、SQL式／不正な未使用order／native projection等を拒否する。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定でSourceアプリのnative race、GORM全体raceが通過し、生成カバレッジは92.7%（基準85%）。実装後の標準suiteもrace有効で通過し、coreは実装98.2%／raw89.1%（基準98%）を維持した。CLI統合検証はaccount-notice／outboxを分割し、コンパイルを含むcommand上限を3分・各グループを8分にして全ケースを保持した。17バイナリ/GORMの依存ゲートも通過。リモートCI・ブラウザー・実npmビルドは未実行。grouped aggregate・sum／average／min／max・汎用projectionは今後の作業。[列の件数集計](ORM.md#column-counts)・[検証](tests/TEST_MATRIX.md)

2026-11-28: Entity Queryへ主キー昇降順の `cursorPage(limit, cursor)` と型付きitems／nextCursor／hasMoreを追加した。offsetと追加countを使わず、削除済み境界から継続できる。既存OR条件・ORM制約の外側にseekをANDし、JOIN／with／class保存・JSON応答・現在のtransactionとrollback／キャンセルを維持する。固定長cursorの版・Entity・方向・位置を検証し、共有ノード／パラメーター枠を初回から予約する。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定で生成アプリのnative race、GORM全体race、既存CRUD／楽観ロックが通過した。生成カバレッジ92.7%（基準85%）、17バイナリ/GORMの依存ゲートと関連self-testも通過した。任意列cursor・汎用JOIN／projection・集計は今後の作業。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[cursorページング](ORM.md#cursor-pagination)・[検証](tests/TEST_MATRIX.md)

2026-11-28: Entity Queryへ `join`／`leftJoin` と関連列の条件・順序を追加した。宣言済みbelongs-toを結合し、親Entityの全列・件数／ページングを維持する。NULL関連、多段／自己参照、OR／whereHas／withとの組み合わせ、class保存とtransaction／rollbackを扱う。列／型／共有ノード・パス上限を検証し、has-many JOIN・非主キー参照・未対応の暗黙target scopeやnative projectionを拒否する。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定で生成アプリのnative race、GORM全体race、既存Entity CRUD／楽観ロックが通過した。生成カバレッジ92.7%（基準85%）、17バイナリ/GORMの依存ゲートと関連self-testも通過し、SQL CIのfixture triggerを追加した。汎用JOIN／projection・集計・cursorは今後の作業とし、coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[明示JOIN](ORM.md#explicit-association-joins)・[検証](tests/TEST_MATRIX.md)

2026-11-28: Entity Queryへ `has`／`doesntHave`／`whereHas`／`whereDoesntHave` とOR系を追加した。宣言済みbelongs-to／has-many、複数段と自己参照の関連をcorrelated EXISTSで絞り込み、関連行による親の件数・ページング重複を避ける。withによる関連class取得・保存と独立して組み合わせ、同じtransactionの未確定データ・rollbackを扱う。関連名／列／型と共有深さ・ノード／パラメーター上限を検証し、空/nullのfiltered callback・不正分岐・未対応の暗黙target scopeを拒否する。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定でSourceアプリのnative race、GORM全体race、既存Entity CRUD／楽観ロックが通過した。生成カバレッジ92.7%（基準85%）、17バイナリ/GORMの依存ゲートと関連self-testも通過し、SQL CIへfixture triggerを追加した。汎用JOIN／projection・集計・many-to-manyは今後の作業とする。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[関連先条件](ORM.md#related-row-existence-filters)・[検証](tests/TEST_MATRIX.md)

2026-11-28: Entity Query BuilderへOR条件と括弧付きのグループを追加した。`orWhere`／比較／IN／NULL系と `whereGroup`／`orWhereGroup` を提供し、専用Conditionsへ一度だけcallbackを渡す。SQLのAND優先順位を保ち、空／null／不正な分岐はResultエラーにする。入れ子8段、全体64ノード／512パラメーターを共有し、ID条件は式全体へANDする。既存ORM側のORも一つの制約として保持し、条件なしの読み取りも含めて共有WHEREツリーを変更しない。両対応版のSQLiteとPostgreSQL／MariaDB／MySQL両affected-row設定でSourceアプリのnative raceが通過した。GORM全体race、既存Entity CRUD／楽観ロック、生成カバレッジ92.6%、17バイナリ/GORMの依存ゲートと最終adapterのsource検査、関連self-testが通過した。SQL CIのfixture triggerを追加した。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[条件グループ](ORM.md#or-and-grouped-conditions)・[検証](tests/TEST_MATRIX.md)

2026-11-27: ORM・Entity・Repository・Query Builderを優先し、生成Entityの `query()` にwhere／比較／IN／NULL条件、orderBy、first／count／exists／getを追加した。既存with／pageと組み合わせ、取得classの保存・実行時のtransaction参加・クエリ分岐の独立性を維持する。生成フィールドの許可リスト、構造化した列引用、値のパラメーター化と型／容量検証を提供する。Source snapshotで文字列・数値・false／0・NULL・日時・bytesを検証し、不透明なSource genericをGoへ渡さない。SQLiteと最低版v0.4.10、PostgreSQL／MariaDB／MySQL両affected-row設定で生成アプリのnative raceが通過した。GORM全体race・既存Entity CRUD／楽観ロック・生成カバレッジ92.6%（基準85%）、17バイナリ/GORMの到達可能脆弱性ゲートと関連self-testも通過した。SQL CIへ契約検査とfixtureのpath triggerを追加した。coreは未変更で、全体suite・リモートCI・ブラウザーは今回未実行。[検索API](ORM.md#filters-ordering-and-result-methods)・[検証](tests/TEST_MATRIX.md)

2026-11-27: `make scheduler --backend interval|cron --lease redis` を追加した。標準workでlease取得後にschedulerを構築・登録し、正常な競合時はstandby待機、onceはskipする。listはRedis非接続でmetadataを取得する。接続/名前/時間の設定検証、TLS標準、所有権喪失と独立エラーの伝播、取消と強制終了後の期限切れを提供する。既存生成物を維持し、上書き・依存/Go設定の変更は明示操作とする。両backendの7親テストがv0.4.12/v0.4.10でplaintext/TLS・証明書拒否・native executable/Go driver race付きで通過した。既存queue/interval/cron CLI通常・race、生成カバレッジ92.6%（基準85%）、17バイナリ/GORMの到達可能脆弱性ゲート、18対象の失敗伝播・compiler cache・branch-flow self-testも通過した。core/adapterは未変更で、全体suite・リモートCI・ブラウザーは今回未実行。[生成worker](REDIS_LEASES.md#generated-scheduler-workers)・[検証](tests/TEST_MATRIX.md)

2026-11-27: 任意の `RedisLeaseStore` を追加した。単一Redis上の協調leaseで、所有token付き取得・自動更新・条件付き解放、独立期限監視と取消、callback/更新処理の終了待ちを提供する。TLS標準・noeviction確認・名前/時間/I/O上限を設け、既存schedulerのrun callbackを受け付ける。実Redisのplaintext/TLS・証明書拒否・16プロセス競合・強制終了回復と、panic解放/取消後の終了待ちのnative検査がv0.4.12/v0.4.10で通常/race通過した。既存Redis cache/quotaの回帰、16バイナリ/GORMの到達可能脆弱性ゲート、17対象の失敗伝播self-testとbranch-flow self-testも通過した。HA/fencing・実行の厳密な重複排除は提供しない。core/CLIは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](REDIS_LEASES.md)・[検証](tests/TEST_MATRIX.md)

2026-11-26: `make scheduler --backend interval|cron` を追加し、任意cronの生成物を標準 `schedule:list/work` へ接続した。明示timezoneの事前検証、登録hook、Taskクラスの共通callback、空/期限到来metadataのJSONと単発/常駐実行を提供する。上書きは明示forceのみ、依存設定は自動変更しない。直接実行のmode検証は登録処理より前に行う。新CLIと既存queue/interval schedulerの通常/race、最低版v0.4.10、生成カバレッジ92.5%、15バイナリ/GORMの到達可能脆弱性ゲートと16対象の失敗伝播self-testが通過した。core/cron adapterは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[CLI](CRON.md#application-entrypoint)・[検証](tests/TEST_MATRIX.md)

2026-11-26: 任意の `CronTaskScheduler` を追加した。5項目cron・明示IANA timezone/UTC・次回日時と稼働metadata・fake clockを提供し、既存のtask callbackを利用できる。1 sweepで取り逃した回をまとめ、同一taskの重複実行を抑止する。無効/到達不能な式・暗黙Local・過大な名前/式/登録数を拒否し、取消・close・callbackエラー・panicの状態解除を定義した。夏時間の欠落/重複・うるう日・曜日/日付条件の実ソース検証と7件のnative検査がv0.4.12/v0.4.10で通常/race通過した。実タイマー起床・実行中取消・16並行sweepも検証した。CIと14バイナリ/GORMの到達可能脆弱性ゲート、15対象の失敗伝播self-testへ追加した。core/CLIは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](CRON.md)・[検証](tests/TEST_MATRIX.md)

2026-11-25: 標準SQLite・任意SQL OutboxのCLIに `--max-jobs` / `--stop-when-empty` を追加した。ack成功件数での上限終了、配送可能な空pollでの終了、独立producer待機と取消を提供し、heartbeat/drainにも接続した。配送/ack失敗を成功扱いせず、遅延中・他workerが所有中のジョブを保持する。capability確認・環境変数固定・ビルド/DB起動前の入力拒否を追加した。Outbox全29ケース、既存queue/scheduler、最低版v0.4.10の新規ケースが通常/raceで通過し、生成カバレッジ92.4%と13バイナリ/GORMの到達可能脆弱性ゲートも通過した。core/SQL adapterは未変更。全体suite・server DB配送・リモートCI・ブラウザーは今回未実行。[契約](OUTBOX.md#bounded-batches-with-the-cli)・[検証](tests/TEST_MATRIX.md)

2026-11-25: 任意SQL Outboxに `runDraining` / `deliverOneDraining` とCLIの `--heartbeat --drain` を追加した。停止要求後は受理済み配送のleaseを延長しながら完了を待ち、次の取得を止める。既存の2項目の設定型と通常の取消動作を維持し、timeout・所有権喪失・配送エラーとCLIの強制終了は成功に置き換えない。対応確認・環境変数固定・DB起動前の入力拒否を追加した。CLI全23ケースの通常/race、4 DBのnative raceとMySQL両モード、最低版v0.4.10、生成カバレッジ92.4%、13バイナリ/GORMの到達可能脆弱性ゲートが通過した。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](OUTBOX.md#draining-an-active-sql-delivery-on-shutdown)・[検証](tests/TEST_MATRIX.md)

2026-11-25: 任意SQL OutboxのCLIに `outbox:work --heartbeat auto|duration --job-timeout` を追加した。生成entrypointの対応確認、引数とlease相対間隔の事前検証、環境変数固定で有効化する。長時間配送・timeout後の再取得・旧entrypoint拒否を検証し、通常の取消は正常停止として扱いながら独立した配送エラーを保持する。v0.4.12の既存CLI一式と新機能、最低版v0.4.10の新機能が通常/raceで通過し、ジェネレーターのカバレッジ92.4%を維持した。13バイナリ/GORMの到達可能脆弱性ゲートと14対象の失敗伝播self-testも通過。coreと既定の固定lease配送は変更していない。全体suite・リモートCI・ブラウザーは今回未実行。[使い方](OUTBOX.md#heartbeat-options-for-the-cli)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意SQL Outboxに `deliverOneWithHeartbeat` / `runWithHeartbeat` と `SQLJobHeartbeatOptions` を追加した。lease/3の既定間隔、最大実行時間、DB待機から独立した期限監視で自動延長する。ID/token/試行数を保ち、延長失敗・所有権喪失・取消/timeout時はcallbackを取り消し、ack/即時retryを抑止する。配送完了時は更新処理の終了を待ち、通常のhandler失敗は保存済みretryに従う。4 DBのnative race・競合claim・ロック待ち中の取消、SQLiteの実SQL障害、最低版v0.4.10と既存16プロセス検証が通過した。13バイナリ/GORMの到達可能脆弱性ゲートとfixture cache self-testが通過。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](OUTBOX.md#automatic-sql-lease-renewal)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意SQL OutboxのCLI配線を追加した。`make outbox --backend` で4 DB向けentrypointを生成し、既存 `outbox:work/schema/failed/retry` と新規 `outbox:discard` で操作する。schemaはDB非接続、保存先は明示migrationと容量照合を要求する。protocol v1の一覧/再投入を維持し、削除はv2を必須にした。引数の事前拒否・環境変数固定、上書き拒否、4 DBのschema、SQLite配送・失敗世代・削除後の容量・SIGTERMと既存通知/SQLite CLIの通常/raceが通過した。CLI生成カバレッジ92.4%（基準85%）を維持。最低版v0.4.10でCLIの型検査と生成物のCLI統合通常/race、13バイナリ/GORMの到達可能脆弱性ゲート、14対象の失敗伝播self-testが通過。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](OUTBOX.md#portable-outbox-cli)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意の `SQLJobOutbox` を追加した。既存Job/OutboxOptions/Lease/Failureを使い、SQLite/PostgreSQL/MySQL/MariaDBへ業務変更とジョブの同時保存、共有容量・所有者付きlease・renew・永続retry/failedを提供する。失敗世代に一致する再投入・削除と容量解放を追加し、本文/稼働中tokenを失敗一覧へ返さない。writer lock後の時刻、InnoDB必須、MySQLの古いsnapshot・両affected-rowモード、4 DBのrace・16プロセス投入/配送と再起動を検証した。最低版v0.4.10のSQLite/race、12バイナリ/GORMの到達可能脆弱性ゲート、13対象の失敗伝播self-testが通過した。通常CI・SQL backend workflowへ統合した。coreは未変更で全体suite・リモートCI・ブラウザーは今回未実行。[契約](OUTBOX.md#portable-sql-job-outbox)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意の `RedisRateLimitStore` を追加した。共通RateLimitStore API、TLS標準・HMAC参照・明示設定・noeviction必須、Redis TIMEと正確なns演算による原子的な予算/共有容量判定を提供する。設定不一致・破損/欠落・ACL/接続障害・メモリ不足は処理を許可せずエラーにする。実Redisのplaintext/TLS・証明書拒否・race、16プロセスの許可3/拒否13、容量5/超過11、HTTP429・再起動後の拒否を検証した。接続処理を共通化して既存cacheも再検証し、通常CIへ統合した。11バイナリ/GORMの到達可能脆弱性ゲートと失敗伝播self-test、最低版v0.4.10の実Redis/race検証が通過した。coreは未変更で、全体suite・リモートCI・ブラウザーは今回未実行。[契約](RATE_LIMIT.md#shared-redis-store)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意の `RedisCacheStore` を追加した。共通CacheStore APIでRedis 7+を使い、TLSを標準にする。公式go-redis v9.23.0を固定し、URL queryによる設定変更を拒否、接続数/待機/再試行を制限する。読取専用scriptの応答サイズ上限、版/期限/値の検証、length-prefixによるアプリ/namespace/key分離とns期限を実装した。実Redisのplaintext opt-in/TLS・認証/ACL・未信頼CA/ホスト拒否・16プロセス・race、長大TTL/期限/取消を検証した。最低版v0.4.10でも実Redis/raceが通過した。通常CIの必須ゲートと10バイナリ/GORMの依存検査へ追加し、脆弱性ゲートが通過した。core本体は未変更で、全体suite・リモートCI・ブラウザーは今回未実行。[契約](CACHE.md#shared-redis-cache)・[検証](tests/TEST_MATRIX.md)

2026-11-24: 任意の `SQLCacheStore` を追加した。CacheStore の同じAPIで SQLite/PostgreSQL/MySQL/MariaDB を使い、明示schema・共有容量、binary namespace/key/value、writer lock 後のTTL・設定照合と失敗時rollbackを提供する。4 DB の実行/race・16プロセス/再起動とMySQLの両affected-rowモード、HTTP/JSON・SQLiteのread-only/破損拒否/抑止DMLを検証した。最低版v0.4.10でもSQLite統合が通過した。通常CI・SQL backend workflowと依存脆弱性ゲートへ追加し、9バイナリ/GORM検査と失敗伝播self-testが通過した。core本体は未変更のため今回はcore/race/coverageを再実行していない。全体suite・リモートCI・ブラウザーは今回未実行。[契約](CACHE.md#shared-sql-cache)・[検証](tests/TEST_MATRIX.md)

2026-11-23: `JobWorker.runJobs` と `queue:work --max-jobs N` を追加した。1〜1,000,000件の成功で停止し、再試行は同じ1件として数える。失敗/取消を伝播し、APIは次のジョブを取り出さずキューを保持する。CLIは不正引数と `--once` 併用をビルド前に拒否し、明示上限では対応版entrypointを要求する。未指定時も継承された上限環境変数を0へ上書きする。コア523件の通常/raceが通過し、実装98.2%（raw89.1%、基準98%）を維持した。worker/schedulerのCLI統合も通常/raceで通過した。生成workerのメモリキューはプロセス終了時に破棄される。[契約](QUEUE.md#worker-command)

2026-11-23: 公開kinmokusei-log v0.2.1・Vasest v0.1.1の対応を確認し、v0.4.12の標準テスト全体をSQLite/React/race・実HTTP 50件/入力検証12件付きで通過した。生成loggingの未指定Application、SQL quotaのDB/時計/処理結果、セッション利用例と失敗Result判定も更新した。コア517件・実装98.2%（raw89.1%）、CLI生成92.4%、GORM/race、SQL account/session/quota、依存脆弱性ゲートが通過した。CI指定はv0.4.12、最低版はv0.4.10。通常PRのCIにも実Vasestを追加した。未公開依存の修正差し替えは使用していない。リモートCI・実サーバーDB・実ブラウザーは今回未実行。[検証範囲](tests/TEST_MATRIX.md)を参照。

以下は過去の移行記録で、当時の未解決項目は上記の最新結果により更新する。

2026-11-23: カバレッジ判定でコンパイラー挿入のnon-null panic分岐だけを識別するよう修正した。実装・コンストラクター本体・明示的assertionの集計とrawを保持し、しきい値98%を維持する。v0.4.12の全517件・競合検査・実装98.2%（raw89.1%）、v0.4.10の実装98.1%（raw93.1%）が通過した。HTML runtime検証も失敗Resultの扱いを更新し、対応Goでの描画と未対応Goでの拒否を確認した。公開依存log/Vasestの課題は残り、CI指定はv0.4.10を維持する。

2026-11-22: SQL account adapterとaccount notice CLIもv0.4.12に対応した。未取得レコード・lease・監査設定とMFAの処理中の結果を明示し、未設定入力はDB/時計参照前にResultエラーで拒否する。SQLiteのrace付き全シナリオと別プロセス・再起動、公開依存を使った生成account notice/Outbox CLIが通過した。カバレッジ基準と公開log/Vasestの課題は残り、最低版・CI指定はv0.4.10を維持する。

2026-11-22: v0.4.12 の全517件のコア機能テストが通過した。`current(null)` の拒否、nullable handler の標準 adapter、検証入力・View・Flash・開発診断・Kernel/TestClient の境界とDIの明示的なinstance値を整備した。notesの認証/復旧/通知・別プロセス間検証、共有SQLite保存先、Entity CRUD・関連取得・楽観ロックも通過した。v0.4.12の既存98%カバレッジ基準と公開依存ライブラリの対応は残り、最低版・CI指定はv0.4.10を維持する。最新の検証範囲と依存差し替えの有無は[テスト行列](tests/TEST_MATRIX.md)を参照。以下の移行記録にある未解決項目は、この最新記録により更新する。

確認日: 2026-11-21。ソース上のバージョンは `0.1.0`。
この文書はリポジトリのコードとテストに基づく実装状況であり、公開リリースの履歴ではない。
到達目標は [DESIGN.md](DESIGN.md)、今後の作業順序は [ROADMAP.md](ROADMAP.md)、
使い方は [README.md](README.md) を参照。

Kinmokusei v0.4.10 を最低バージョンとし、JSON snapshot、明示的な入力 adapter、ネイティブな型契約を保持する DI / 認証 / イベント格納へ移行した。`RequestInput<T>` は検証後の値を返す。JSON decoder と HTML data projection の変更点は [入力検証](REQUEST_VALIDATION.md)、[cache](CACHE.md)、[view](VIEWS.md) を参照。

CLI 本体の null 許容性を明示し、Kinmokusei v0.4.10 / v0.4.12 で型チェック・ビルドに対応した。終了待ち・停止エラーの有無、起動前/停止後のプロセス状態、受信シグナルを明示し、複数の停止エラーの原因を保持する。フレームワーク本体・生成アプリの v0.4.12 移行は未完了であり、アプリのコンパイルと CI の指定は v0.4.10 を維持する。検証範囲は [テスト行列](tests/TEST_MATRIX.md) を参照。

本体も両版の型チェックを通過した。DI・認証状態・session/cache/storage・イベント・通知の取得成否、ライフサイクルの任意フック、再設定チケット/宛先・Outbox lease の有無を明示した。汎用型の不正な空値生成を除去し、`clearRequestLog()` と利用例・生成フックも更新した。v0.4.10 の全コア/race と98%基準を維持する。v0.4.12 の全コア検証は Go から渡された不正な callback 設定の検証で panic する課題が残り、生成アプリ・依存ライブラリの移行も未完了。

登録・password の計算制限/ポリシー・予備コード verifier は、Go から渡された必須 callback の欠落を実行前に Result エラーで拒否するよう修正した。DI factory の省略・不正な resolver/container とログ/エラーハンドラーの解除も null 許容性を明示した。これらの回帰テスト17件を v0.4.12 で確認した。ほかの保存先 callback・任意引数・戻り値の境界は引き続き移行対象。

password 変更・再設定・復旧先確認でも callback の欠落を検証し、保存先からのアカウント/確認情報の不在を nullable な戻り値で明示した。不在時は既存のエラー/チケットなしへ分岐し、policy・hash・書き込みへ進まない。SQL account adapter、notes と実行例の戻り値・欠落チェックも更新した。

権限変更・TOTP 因子の lookup とセッション属性の取得結果も null 許容性を明示した。権限情報の不在は認可/policy/更新の前、TOTP 因子の不在は clock/消費の前に拒否する。資格情報付きセッション・再認証の構成不備も callback を実行せず Result エラーにし、不正な属性取得結果で認証を許可しない。SQL account/session adapter と利用例も更新した。

セッション保存先の create/load/rotate の空結果も既存の Result エラーで拒否し、キャンセル優先・Cookie 非発行を維持する。標準 memory/SQL adapter を更新し、全セッション失効の構成不備と未指定 Context も削除/Cookie 操作の前に拒否する。認証 callback として使う `current` の型は維持しており、v0.4.12 の Go `current(nil)` 境界は未解決。

キャッシュとレート制限の保存結果も nullable な戻り値で明示し、不正な結果を未ヒットやアクセス許可に変換せず既存の Result エラーで拒否する。JSON decoder・識別 callback・DB/clock の欠落検証を移行し、標準 adapter と共有キャッシュ/notes を更新した。認証・メール配送の予算も不正な判定では後続の処理を許可しない。

ジョブの投入・取り出しと失敗記録の欠落も Result エラーで拒否し、不正な取得結果ではハンドラー・再試行・失敗記録を開始しない。worker/scheduler の callback・clock、fake の matcher 検証を移行した。不正な定期実行登録では clock を読まず、名前を予約しない。既存の実行順序・重複抑止・commit 後の配送を維持する。

メール/通知の未設定入力・構成不備も Result エラーで拒否する。標準 adapter の直接呼び出し、添付一覧・再設定宛先の null 要素、HTML template・通知 worker/dispatcher・私的 mailer の broker 欠落を検証し、配送・宛先検索・token 発行を始めない。不正入力は既存添付・fake 履歴/障害注入・channel 登録状態を変更しない。公開 callback の nullable 引数と入力配列の型は [通知](NOTIFICATIONS.md) と [認証](AUTHENTICATION.md#private-reset-mail-delivery) に記載した。v0.4.12 の対象187件の通常/race、v0.4.10 の全コア/race と実装98.0%基準、notes・通知 job・SQLite Outbox を検証した。全体の v0.4.12 移行は引き続き未完了。

Outbox の lease・配送 callback・DB/clock の欠落検証も移行した。拒否時は時計・DB に進まず、ジョブの試行回数・所有 token・期限を変更しない。`OutboxLease` はコンストラクターの入力ジョブもコピーし、呼び出し元の後続変更から snapshot を保護する。所有確認だけの receipt はジョブなしを許容し、`job()` は `Job | null` を返す。v0.4.12 の対象209件の通常/race、v0.4.10 の全コア/race・実装98.0%基準、Outbox/通知 job と生成 Outbox・account notice CLI を検証した。[契約](OUTBOX.md) と [検証範囲](tests/TEST_MATRIX.md) を参照。

SQL の通常/rollback 専用トランザクション、commit 後イベントの callback・DB・配送先と SQL 登録の Kernel 欠落も Result エラーで扱うよう移行した。不正設定では接続や BeginTx に進まず、イベント scope と予約済みイベント/ジョブを保持する。設定を直して実行すると commit 後に一度だけ配送し、完了後の scope は再利用できない。v0.4.12 の対象225件の通常/race、v0.4.10 の全コア/race・実装98.0%基準、生成 Repository・SQLite API の保存/rollback/配送と通知 job・Outbox を検証した。[SQL](DATABASE.md)・[イベント](EVENTS.md)・[検証範囲](tests/TEST_MATRIX.md) を参照。

SQL seeder・型付き factory・一時 SQLite テスト DB の欠落検証も移行した。後続/対象外環境の seed や後続 migration の callback 欠落でも、処理を一部実行せずバッチ全体を拒否する。factory は0件でも必須設定を検証し、型付き callback のまま T の契約と rollback 専用処理を保つ。検証済み日本語文字列の生成/保存/確認と rollback をソース側でも確認した。v0.4.12 の対象237件の通常/race、v0.4.10 の全コア/race・実装98.0%基準、生成 seeder の繰り返し実行・環境制限・一時DBを検証した。[seed](SEEDING.md)・[fixture](DATABASE.md#typed-test-fixtures)・[検証範囲](tests/TEST_MATRIX.md) を参照。

冪等処理の store/work callback 欠落も型で明示し、transaction の構成不備とともに処理開始前に拒否する。callback の実行期間と単一呼び出しを管理し、終了後の後呼び出し・並行した二重実行を拒否する。処理完了を待たずに戻る adapter は成功とせず、既存の失敗・commit 後の配送失敗と型付き再送結果を保つ。v0.4.12 の対象247件の通常/race、v0.4.10 の全コア/race・実装98.0%基準、両版の class/struct 実行例と生成 API/HTML workflow を検証した。[契約とadapterの責務](IDEMPOTENCY.md)・[検証範囲](tests/TEST_MATRIX.md) を参照。

HTTP 認証/認可と名前付き policy の callback/catalog 欠落も型で明示し、middleware 登録・認証構成の変更前に拒否する。rule 欠落は ability 名を予約せず、policy の Context 欠落は rule 実行前にエラーにする。既存の required Context/principal 引数と直接 verifier 指定を保ち、修正後の401/403/200経路・未知 ability の拒否・取消と運用エラーを検証した。v0.4.12 の対象260件の通常/race と認証例、v0.4.10 の全コア/race・実装98.0%基準と生成 API/HTML workflow を確認した。[契約](AUTHENTICATION.md)・[検証範囲](tests/TEST_MATRIX.md) を参照。

型付きイベント listener とセキュリティ監査の設定欠落も移行した。listener 欠落はイベント名/型を予約せず、修正後の配送順と型の固定を維持する。監査の append/clock・key 設定不備や不正 action/outcome/source は時計/保存前に拒否し、既存 HMAC・個人情報の参照値化・UTC・上限と失敗伝播を保つ。v0.4.12 の対象270件の通常/race とイベント/fake 例、v0.4.10 の全コア/race・実装98.0%基準、生成 API の commit 後イベントと notes の認証/監査・セキュリティ統合を検証した。[イベント](EVENTS.md)・[監査](SECURITY_AUDIT.md)・[検証範囲](tests/TEST_MATRIX.md) を参照。

migration 定義出力とサーバー DB テスト fixture の設定欠落も移行した。up/down callback 欠落では処理を呼ばず、既存ファイルを変更せず新規出力も作らない。fixture は管理用 DB・接続情報 callback の欠落をパス確認/接続/DDL前に拒否し、借用 pool を閉じない。v0.4.12 の対象280件の通常/race、v0.4.10 の全コア/race・実装98.0%基準、migration CLI 出力照合と3 backend の fixture 型検査を確認した。実サーバー DB は今回作成していない。[migration](MIGRATIONS.md)・[DB](DATABASE.md)・[検証範囲](tests/TEST_MATRIX.md) を参照。

## 現在地

目標は、Symfony のような重厚なフルスタック構成と、Laravel くらい直感的な使い心地を備えること。
以下はその到達目標に対する現在の実装状況。

Kinmokusei で HTTP アプリケーションを作り、テストして実行する基盤は実装済み。
Gin を HTTP エンジンとして使い、Kranbelk がルーティング、Context、Result エラー処理、
リクエスト制御、サーバーの起動・終了、プロジェクト生成を提供する。

型付き設定、ログ adapter、DI と provider のライフサイクル、HTTP ポリシー、型付き認証・認可と名前付きポリシー、rate limit、ヘッダーと URL-encoded フォームの CSRF、メモリ・SQL session store と Cookie adapter、TTL cache、ローカル file storage、型付き同期イベントと SQL commit 後配信、cache / storage / event のテスト用 fake を実装済み。永続化は SQL 接続・transaction 境界、任意の GORM adapter とタグ付き model 生成、独立した SQLite CRUD・migration 実用例を実装。M6 は名前付きルート、HTML View、交換可能な flash adapter、型付きフィードバック、入力復元・エラー表示・成功通知のフォーム例に加え、SQL アカウントと役割で読み書きを分けた SQLite HTML / JSON CRUD まで実装。DB を選択した生成アプリは SQL / GORM の設定・DI・起動/終了処理を配線する。`make entity` で class Entity と値 struct・基本 CRUD の mapper / Repository を生成する。nullable と型付きの複数段関連読み込みを実装。共通の登録・パスワード変更・role 変更の基盤を実装。共通再設定 broker は実装済み。notes の任意 redeem API は接続済み。HTML redeem も接続済み。任意の SQLAccountStore で4 DBの共通アカウント保存先を提供。確認済み宛先の任意 migration と所有確認/削除・配送 resolver を提供。運用者設定の SQL TOTP と、秘密を外部に保持した準備・復元・所有証明付き有効化/交換/解除を提供。任意の変更監査を同じ transaction で保存できる。イベント通知の Outbox を提供。自己管理画面と本人向け宛先 snapshot の標準統合は未実装。
アプリケーションは現時点でも Go や別の Kinmokusei ライブラリを明示的に組み合わせられるが、
それを Kranbelk の組み込み機能として数えてはいない。

## 再利用できる SQL アカウント保存先

任意の `adapters/sql-account` が登録・パスワード変更・ロール変更・再設定を既存サービスへ接続する。
SQLite/PostgreSQL/MySQL/MariaDB の共通 schema、資格情報のバージョンと proof の原子的な更新、
SQL 照合順序に左右されない比較、writer lock 後の期限判定を提供。
`accounts.version` を CredentialSessions に接続できる。
既存 notes の監査・MFA・配送を含む repository は維持し、標準 adapter への移行は自動で行わない。
[契約と制約](AUTHENTICATION.md#shared-sql-account-store)・[実行例](examples/sql-account/README.md)。
4種類の実 DB、各16プロセスの登録/再設定、SQLite race、セッション失効、拡張した依存脆弱性検査が成功。

## 標準 SQL 保存先の確認済み再設定宛先

`sqlAccountRecoverySchema` による追加 migration と、`recoveryAddressAdapter` / `passwordResetRecipients` / `removeRecoveryAddress` を提供する。
確認待ちと確認済みを分離し、所有確認・削除時に資格情報の version 更新と reset proof 失効を同時確定する。
単一 SQL 文で宛先と version を読み、アカウントの再作成時に孤立した旧宛先を引き継がない binding を保持する。
公開受付・自己管理画面・本人向け宛先 snapshot の標準統合は別途必要。運用者設定の SQL TOTP は独立した任意 migration で提供。既存 notes の実装は維持する。
[契約](AUTHENTICATION.md#sql-recovery-destinations)。
4 DB の通常・16プロセス確認、途中書き込み失敗の全体 rollback と SQLite race、実 Cookie session 拒否、依存脆弱性検査を確認。

## 標準 SQL 保存先の TOTP

`sqlAccountTOTPSchema`、`configureTOTP`、`totpVersion` / `totpAdapter` により、
運用者設定の TOTP を4種類の SQL backendへ接続する。秘密は保護された設定/外部 resolver に置き、
DB には fingerprint・因子 ID・使用済みカウンターのみを保存する。設定再読込で watermark を戻さず、
欠損や秘密の不一致は password-only に落とさずエラーにする。初回設定時は資格情報 version と proof を同時更新する。
準備情報は任意の `sqlAccountTOTPSetupSchema` で保存し、`prepareTOTP` / `restoreTOTPSetup` と
`enableTOTP` / `replaceTOTP` / `disableTOTP` で期限付き・単一消費の確定と資格情報/proof の同時失効を提供。
交換/解除には現在の password snapshot と fresh TOTP、交換先にも所有証明を要求する。
自己管理画面・通知統合は別途必要。SQL backup code は別 migration で提供。[契約](MFA.md#shared-sql-account-totp-storage)。
4 DB の16プロセス、実 HTTP の password/TOTP login、途中失敗 rollback、SQLite race、依存脆弱性検査が成功。

## 標準 SQL 保存先の MFA リカバリーコード

`sqlAccountRecoveryCodeSchema`、`issueRecoveryCodes`、`recoveryCodeVersion` / `recoveryCodeAdapter` を提供する。
1–20個の予備コードを fresh password/TOTP で発行し、DB には digest と世代だけを保存する。
再発行時は旧一式を原子的に置き換え、TOTP 因子 ID と watermark を保ったまま資格情報 version を更新する。
失敗時は旧コード一式を保持し、使用した TOTP は消費済みのままとする。`SQLRecoveryCodeBatch` は commit 後にだけ返す。
公開 endpoint・自己管理画面・本人向け宛先 snapshot の標準統合は別途必要。[契約](RECOVERY_CODES.md#shared-sql-account-recovery-codes)。
4 DB の16プロセス、HTTP の login/再発行/本人 session 再束縛・他 session 失効、途中失敗 rollback、SQLite race、依存脆弱性検査が成功。

## 標準 SQL 保存先の変更監査

任意の `sqlAccountAuditSchema` と `withAudit(key, context)` により、登録・password/role/reset・
復旧先・MFA の変更と keyed reference のみの監査行を同じ transaction で保存する。
監査障害は変更を rollback し、先に消費した TOTP は消費済みのまま保持する。
request/job ごとの保存先コピーで操作主体を分離し、対象主体は実際の変更から確定する。
イベント通知の Outbox は別の任意 migration で提供。自己管理画面・保持/閲覧の標準統合は別途必要。[契約](SECURITY_AUDIT.md#shared-sql-account-mutations)。

## 標準 SQL 保存先のイベント通知

任意の `sqlAccountNotificationSchema` と `withNotifications(options)` により、変更・監査・
イベントの配送予約を同じ transaction に保存する。配送は独立ワーカーの `SQLAccountEventOutbox` で行う。
共有 guard による容量/lease の調停、期限後の再取得、再試行と失敗保持を4 DBへ提供する。
秘密値・生の主体/宛先を含めず、監査 ID を再配送時の重複防止にも使える。
失敗一覧と世代照合付き再投入/削除 API、所有権を保つ明示 lease 延長・取消可能な継続 poll も提供する。任意の `make account-notices` と work/schema/failed/retry/discard CLI、signal 転送と DB 終了処理も提供する。配送先・チャネル・本人向け宛先 snapshot・運用者の認可/保持方針はアプリ所有。[契約](ACCOUNT_NOTIFICATIONS.md)。

## 依存関係のセキュリティ検査

CLI、API/HTML/SQLite の生成アプリ、notes、SQL quota / account と任意生成の account-notice worker の8バイナリと GORM ソースを
固定版 govulncheck で検査する。検出・検査不能・ビルド失敗は CI の必須チェックを失敗させる。
Unicode / HTTP の依存下限と HTML runtime の Go 下限を更新した。
検査範囲・制約とアプリ自身の配布物を検査するコマンドは
[SECURITY.md](SECURITY.md#dependency-vulnerability-checks) を参照。
Go 1.26.11 / Kinmokusei v0.4.11 で実スキャン、core 通常/race、notes、GORM Pure Go/race、
旧 runtime 拒否と CI gate の失敗伝播を確認。実装 coverage は98.2%（raw95.4%、除外変更なし）。
標準スイート全体とリモート CI は今回未実行。

## HTTP とアプリケーション基盤

| 領域 | 実装済み機能・主な API | 現在の仕様・制約 |
| --- | --- | --- |
| アプリケーション | `createApplication()`、`Application` | Gin ベース。panic recovery は標準で有効 |
| ルーティング | GET / POST / PUT / PATCH / DELETE / HEAD / OPTIONS、`handle`、ネストした `group` | 登録は明示的。コントローラーのメソッド値を渡せる。デコレーターによる自動登録は未実装 |
| 名前付きルート | `getNamed` / `getNamedResult` / `postNamedResult` / `handleNamed` / `handleNamedResult`、`urlFor` / `urlForQuery` | アプリとネストグループで名前を共有。通常 `/:id` と終端 `*path` に対応し、catch-all は階層を保って各区間を escape。dot/曖昧値・区間/byte/展開後サイズを制限。query は配列で繰り返し値を渡し、キーを整列・値順を保持して escape。[catch-all](ROUTES.md#catch-all-paths)・[query](ROUTES.md#query-parameters) |
| HTML View | `createViewSet`、`ViewSet.addPage` / `addParsed` / `render` | `html/template` によるレイアウト・部品・ページ、文脈に応じたエスケープ、描画後の一括送信。自動 reload は未実装 |
| Result ルート | 各 HTTP メソッドの `*Result`、`handleResult` | `Result<void>` と `?` によるエラー伝播。失敗時は後続処理を中断 |
| ミドルウェア | アプリ・グループの `use` / `useResult`、`next`、`abort` | 保護対象のルートより前に登録する。前処理・後処理に対応 |
| エラー処理 | `onError`、既定の汎用 500、404 / 405 のカスタマイズ | グループもアプリのエラーハンドラーを共有。送信済みレスポンスは上書きしない。panic は Gin recovery が扱う |
| 開発用エラーページ | `DevelopmentErrorPage`、`DevelopmentErrorDetails`、`createDevelopmentErrorPage` | 既定無効、明示 development・実接続/Host の loopback・認証・HTML 優先時のみ診断文と静的 route を表示。raw 例外/stack/入力を自動公開せず、失敗・JSON・close は汎用500。出力上限・escaping・no-store/CSP。[契約](DEVELOPMENT.md#authenticated-development-error-pages) |
| リクエスト情報 | パス変数、query / queryOr / queryAll、header、cookie、method、path、clientIP | queryAll は繰り返し値を独立した配列で返す。既定では転送 IP を信頼しない。IP / CIDR の明示的な信頼設定を提供 |
| リクエスト内の値 | `setRequestString` / `requestString` | ミドルウェアからコントローラーへ文字列を共有。空のキー・欠落・型違いは Result エラー。リクエスト間で分離 |
| 送信元の追加保護 | `originProtection`、`OriginProtectionOptions`、`defaultOriginProtectionOptions` | unsafe method の Origin / Referer を固定リストで照合し、Fetch Metadata の曖昧値と未確認 same-site / cross-site を拒否。厳密な欠落拒否が既定で、互換方針は明示設定。本文を読まずに403 / no-storeとVaryを設定。認証・CSRFは別途必要。[契約](HTTP_POLICY.md#origin-and-fetch-metadata-protection) |
| 宛先 Host の制限 | `Application.allowedHosts` / `handler`、`TestClient.forHost` | 明示した DNS/IP とポートを router / 自動 redirect より前に照合し、未許可・不正 Host を400 / no-storeで拒否。転送 header は非信頼。標準 server・Kernel・TestClient で共通適用。任意の native engine 直接起動は対象外。[契約](HTTP_POLICY.md#allowed-request-hosts) |
| CORS | アプリ・グループの `cors`、`CORSOptions` | 明示 origin / method / header、credentials、204 preflight、403 拒否、Vary。グループは対応する OPTIONS ルートが必要 |
| CSP | `csp`、`CSPOptions`、`defaultCSPOptions`、`Context.cspNonce` | opt-in の構造化 directive、強制 / report-only header、32-byte 暗号乱数 nonce。設定は不変化し、header injection と固定 nonce を拒否。nonce は request 内の policy 間で共有し別 request と分離。ViewSet は明示的なデータ束縛と no-store に対応。report collector と全 directive の意味検証はアプリ所有。[契約](HTTP_POLICY.md#content-security-policy-and-nonces) |
| HSTS | アプリ・グループの `hsts`、`HSTSOptions`、`defaultHSTSOptions` | opt-in。直接 TLS または明示した TLS 終端プロキシの単一 scheme 宣言だけに応答する。IP 転送とは独立した信頼設定。秒数・subdomain・preload を指定し、設定は登録時に保持する。既定300秒・subdomain/preload なし。TLS・redirect・ドメイン登録は行わない。[契約](HTTP_POLICY.md#http-strict-transport-security) |
| 認証・認可 | `authenticate<T>` / `authorize<T>` / `authorizeAbility<T>`、`PolicySet<T>`、`PrincipalKey<T>`、`principalFromContext`、`bearerToken` | 名前付き能力を共有し、未登録能力は拒否。401 / 403 / 障害を分離し、request scope へ型付き主体を伝播。session store や credential 検証は選択した adapter が所有。notes は任意の共有 SQL session / flash / 属性と安定した再確認署名鍵を設定で接続 |
| 再設定の共通基盤 | `PasswordResetBroker`、`PasswordResetStore`、`PasswordResetTicket` / `PasswordResetChallenge` | 256-bit token、subject/version/期限を結んだ digest のみ保存、既定15分・再発行/単一使用。policy/hash 前の proof と hash 後の期限を確認し、保存先が password/version 更新・proof 消費を同時確定。notes の保存先/任意 redeem API を接続。私的メール API も提供。notes の確認済み宛先保存・変更時失効も提供。任意 SMTP 設定と起動時検証/終了時取消も提供。所有確認と匿名 JSON 要求/私的 worker も提供。任意 SQLAccountStore は4 DBで提供。確認宛先の所有確認/削除・私的配送は接続済み。監査/通知の標準統合は未接続。[契約](AUTHENTICATION.md#password-reset) |
| 私的な再設定メール | `PasswordResetMailer`、`PasswordResetRecipients` / `PasswordResetRecipient`、`createMemoryPasswordResetRecipients` | アプリが別途確認した宛先だけを選択。固定 HTTPS form URL と本文だけの token、期限付き transport、未知の宛先は発行なし。snapshot の UTF-8/件数/byte 上限、取消/close と曖昧な配送失敗を扱う。宛先 version 固定と notes の永続保存・変更/削除時の原子的失効を提供。任意 SMTP 設定・起動時検証・終了時取消を提供。本人の password/MFA を要求する削除 API・変更時監査を追加。確認待ち/所有確認の私的 API も追加。認証付き JSON 入口と共有配送予算を追加。所有確認 HTML も提供。匿名要求は別途 opt-in の非同期 JSON API で提供。[契約](AUTHENTICATION.md#private-reset-mail-delivery) |
| 復旧先の本人削除・監査 | notes の任意 `DELETE /session/password-reset/address`、`SecurityAction.RESET_ADDRESS_CHANGE` / `RESET_ADDRESS_REMOVE` | session/CSRF・現在の password/MFA・quota/gate と writer 内の認証版確認。変更/削除・binding/proof 失効・監査を原子的に保存。既存履歴の migration と rollback、MFA の単一使用・session 維持を検証。[API](examples/notes/README.md#remove-your-reset-address) |
| 新しい復旧先の所有確認 | `RecoveryAddressBroker` / `RecoveryAddressStore` / `RecoveryAddressChallenge` / `RecoveryAddressTicket`、`RecoveryAddressMailer` | 確認待ちと利用中の宛先を分離。別用途256-bit token・期限・digest 保存・版固定。notes は開始/確定時の現在の password/MFA と migration 24–25、公開/binding/proof/監査の原子的保存を提供。任意の認証付き JSON API・SMTP 設定・共有 account/宛先/全体予算を追加。同じ設定/view root による所有確認 HTML も提供。匿名要求と旧宛先通知は別途 opt-in の Outbox dispatcher で提供。[契約](AUTHENTICATION.md#confirming-a-new-recovery-address) |
| 復旧先の所有確認フォーム | notes の任意 `/web/recovery-address` / `verify` / `complete` と2つの POST | enrollment 設定/view root に連動した reader link、認証/CSRF・body-only/段階別入力、現在の password/MFA と JSON 共通の送信枠。秘密値非再表示・非 flash、固定 PRG と失敗/再送制御。Chrome desktop/mobile を検証。[使い方](examples/notes/README.md#html-recovery-address-enrollment) |
| メールの配送予算 | `MailDeliveryLimiter` / `MailDeliveryLimitOptions`、`createMailDeliveryLimiter` | 既定 account 3件/15分・宛先3件/時・全体100件/時。HMAC key、宛先表示名/大小文字の保守的統合、3軸順次確保と失敗時の枠保持。notes 認証付き所有確認 API は SQLite 共有・固定キー必須、MFA 確認後/発行前に適用。[契約](RATE_LIMIT.md#mail-delivery-budgets) |
| 復旧証明の期限切れ保守 | notes の `recovery:prune` と `recovery-prune` wrapper | reset/address proof 合計1–1000件×1–100バッチの削除。既存 DB/history/対象 schema・index を照合し、writer lock 後の時刻で期限判定。バッチ rollback・8プロセスの単一削除・有効 proof/アカウント/binding/tombstone/監査保持を検証。[使い方](examples/notes/README.md#recovery-proof-cleanup) |
| notes の再設定 redeem | `KRANBELK_NOTES_PASSWORD_RESET=1`、`POST /session/password-reset` | 既定は route なし。匿名 session/CSRF・専用 quota・共有 hasher gate を適用。SQLite の proof/password/監査を同一 transaction、期限を writer lock 後に確認。旧 bound session を拒否し role/MFA は保持。HTML フォームも接続。匿名要求は別途 opt-in。私的 SMTP と認証付き所有確認 API は別途 opt-in。[契約](examples/notes/README.md#redeem-a-password-reset-token) |
| 匿名の再設定要求 | notes の `KRANBELK_NOTES_RESET_REQUESTS=1`、`POST /session/password-reset/request`、`recovery:work` | HTTP では account/宛先を検索せず、session/CSRF・共有 IP/subject/全体予算と subject/time の有界保存だけを実施。空202・subject 拒否の非公開、別 worker で現在の確認済み宛先・配送予算・version 固定の発行。10分期限・一試行と曖昧失敗時の非再発行、設定固定・MFA 読込・通知枠200件の確保・8プロセスを検証。[契約](examples/notes/README.md#anonymous-reset-requests) |
| 匿名の再設定要求フォーム | notes の `/web/password-reset/request` と `/web/password-reset/requested` | 公開要求設定/view root とログイン link に連動。匿名 session/CSRF・一意の body field・JSON 共通予算、入力を view/flash/URL に保存しない画面。既知/未知/抑止の固定303・再読込時の非送信と generic error、Chrome desktop/mobile と worker 配送→再設定を検証。[フォーム](examples/notes/README.md#html-reset-requests) |
| 再設定完了通知 | `PasswordResetNoticeOptions` / `createPasswordResetNotice`、notes の `KRANBELK_NOTES_RESET_NOTICES=1` | 固定 sender/HTTPS help URL と引用付き account 名、password/token なしの text 通知。notes は確認済み宛先 snapshot・password/proof/監査を同時保存し、失敗時は全体 rollback。独立 opt-in の設定固定、API/HTML・MFA 保持・単一消費・配送後の再試行と combined worker を検証。[契約](examples/notes/README.md#reset-completion-notices) |
| 復旧 HTML | `/web/password-reset`、body 限定 POST、秘密値のない完了画面 | flag と views が有効な場合だけ login link/route を登録。確認入力・API 共通 quota/監査、CSRF・query/重複/未知 field 拒否。token/password を再表示・flash 保存せず、成功は303。script なし・mobile viewport。[契約](examples/notes/README.md#html-password-reset) |
| rate limit | `rateLimit`、`RateLimitOptions`、`RateLimitStore`、`MemoryRateLimitStore`、`SQLiteRateLimitStore` | 明示 IP / account キー・保存先、固定窓・キー数上限・期限回収。429 / Retry-After / no-store、障害時は Result エラー。任意の SQLite store は同一 DB の別プロセス・再起動後で予算を共有。HMAC キー参照・設定不一致拒否・原子的な上限判定と、枠を消費しない起動時 configure を提供。notes は一つの保護された鍵設定で共有保存先を選択し、鍵の欠落・変更で起動を拒否。任意 SQL adapter により PostgreSQL/MySQL/MariaDB も提供。任意 Redis adapter も提供 |
| 他 DB の共有 quota | 任意の `SQLRateLimitStore` / `sqlRateLimitSchema`、`createSQLRateLimitStore` | SQLite/PostgreSQL/MySQL/MariaDB で同じ RateLimitStore を提供。明示 migration・別テーブル/HMAC domain、設定/鍵/容量固定、guard lock 後の時刻と原子的な期限回収・予算/容量。InnoDB 必須、HTTP429、独立 pool・キャンセル・rollback・各16プロセスを検証。[契約](RATE_LIMIT.md#shared-sql-store) |
| Redis共有 quota | 任意の `RedisRateLimitStore` / `defaultRedisRateLimitOptions` / `createRedisRateLimitStore` | 同じRateLimitStore API、TLS標準・HMAC参照・明示configure・noeviction必須・server TIME・正確なns期限。原子的な予算/共有容量、設定/破損/ACL/接続障害はエラー。standalone endpoint、1–10000枠。[契約](RATE_LIMIT.md#shared-redis-store) |
| 認証試行の保護 | `AuthenticationLimiter`、`AuthenticationLimitOptions` | IP とアカウントの quota を認証前に照合。HTML / JSON 間で共有し、識別子は HMAC-SHA256 でキー化。429 / Retry-After、保存先障害で認証を停止。notes の登録・パスワード/role 変更・session 発行にも接続。[契約](RATE_LIMIT.md#authentication-attempts) |
| MFA リカバリーコード | `createRecoveryCodes`、`RecoveryCodeVerifier`、subject/version を含む digest | 160-bit、1–20個の生成、原子的な単一消費。notes は fresh password/TOTP と CSRF で10個を発行し、旧コード・session を失効。保存失敗は set/version を rollback、TOTP counter は保持。発行・回復 login・再確認・password 変更を HTTP/SQLite で検証。[契約](RECOVERY_CODES.md) |
| TOTP 二要素認証 | `TOTPVerifier`、`TOTPStore`、`TOTPVerification` と setup helper | 30秒・6/8桁の HMAC-SHA1、厳密な形式と時刻窓、factor version / counter の原子的消費。notes は管理者の任意 TOTP を login・再確認・password 変更へ適用。秘密鍵はサーバー設定に保持し、SQL は ID・fingerprint・counter のみ保存。Passkey / self-service 登録・復旧は未実装。[契約](MFA.md) |
| 重要操作の再認証 | `RecentAuthentication`、`RecentAuthenticationOptions` | session / subject / credential binding に結び付いた期限付き HMAC 証明。notes は role 変更・全 session logout に5分以内の確認を要求し、`POST /session/confirm` で ID/CSRF を更新。別ログインへのコピー・通常更新での再利用を拒否し、絶対期限を維持。認証強度の汎用判定は別途設計する。[契約](AUTHENTICATION.md#recent-authentication) |
| CSRF | `csrf` / `csrfForm` / `csrfMultipart`、`CSRFOptions` / `FormCSRFOptions` / `MultipartCSRFOptions`、`createCSRFToken`、`csrfTokenMissing` | サーバー保持 token の明示 callback、専用ヘッダーまたは URL-encoded hidden フィールドの照合、403 / 障害の分離。既存のヘッダー方式は本文を読まない。URL-encoded は 64 KiB 上限。multipart は本文・part 数を制限して一時ファイルなしに照合し、後続の upload / form 用に本文を復元する。重複・file token・壊れた本文と query token を拒否 |
| session | `SessionStore`、`MemorySessionStore`、任意の `SQLSessionStore`、`SessionManager`、`SessionOptions`、`SessionRevocationStore`、`SessionRevoker`、`SessionFlashStore`、`SessionAttributeStore` | メモリ保存と SQL による共有・永続保存、idle / absolute 期限、Cookie 属性、ID / CSRF token の更新・失効。SQL flash と任意属性は追加 migration で有効化する。本人の全 session 失効は独立した adapter で提供し、subject の byte 一致と他アカウント保持を検証。`pruneBatch` は期限切れ行を1回1–1000件まで削除。notes は既存 DB・鍵を照合する件数/回数上限付きコマンドを提供し、初期化は行わない。総行数上限・定期実行はアプリ所有。SQLite・PostgreSQL・MariaDB・MySQL で実 DB 検証済み |
| cache | `CacheStore`、`MemoryCacheStore`、`SQLiteCacheStore`、`FakeCacheStore`、`CacheRead`、`putCachedJSON` / `getCachedJSON` | 名前空間と TTL、上限付きメモリ保存、型付き JSON、差し替え可能な callback。SQLite は同一ファイルで値と容量設定を共有し、writer lock 後の TTL / 容量判定と再起動後の保持、read-only hit を提供。fake は独立状態・可変時刻・一回限りの障害注入に対応。[共有キャッシュ](CACHE.md#shared-sqlite-cache) |
| file storage | `StorageStore`、`LocalStorageStore`、`FakeStorageStore` | 交換可能な callback とバイナリ保存・取得・削除、任意の公開URL。ローカル実装は `os.Root` でパスを閉じ込め、fake は独立したメモリ保存と一回限りの障害注入を提供。32 MiB 上限。streaming・remote backendは未実装 |
| イベント | `EventKey<T>`、`EventDispatcher.on<T>` / `dispatch<T>`、`SQLDatabase.withTransactionEvents`、`FakeEventDispatcher` | 型付き同期配信、登録順、失敗伝播、SQL commit 後配信。fake は指定した key の配信内容と一回限りの失敗を記録。同期 listener の自動永続化は未実装。job の永続 staging は SQLiteOutbox / 任意SQLJobOutboxを選択可能 |
| job / queue | `Job`、`JobQueue`、`MemoryJobQueue`、`FakeJobQueue`、`JobWorker`、`JobRetryOptions`、`MemoryFailedJobStore`、`SQLAfterCommitEvents.enqueueJob`、`notificationDeliveryJob` | 上限付き FIFO、名前付き handler、指数 backoff、失敗記録、SQL commit 後の通知ジョブ投入。fake は投入履歴・一回限りの障害注入を提供。`make job` と `queue:work` の生成・起動を提供。メモリ実装は at-most-once。永続 staging と lease 配送は SQLiteJobOutbox / 任意SQLJobOutboxを選択。詳細は [QUEUE.md](QUEUE.md) |
| 永続 Outbox | `SQLiteJobOutbox` / `renew`、`OutboxOptions`、`OutboxLease`、`OutboxFailure` | 業務更新と job を同時に保存。lease/token、保存済み試行数・再試行・failed 状態・容量上限、停止後再取得・古い owner の完了拒否。明示的な `renew` は所有者 token と試行回数を保ち、期限を短縮・加算しない。所有権の時刻は writer lock 後に照合。安定 ID を配送先へ渡す。SQLite の別接続・同時投入/取得と通知の再起動後配送を検証。重複配送は起こり得る。SQLite project は `outbox:work` / `outbox:schema` 用 entrypoint とキャンセル可能 poll を生成し、共有 DB と停止後の再取得を検証。`failed` / `requeueFailed` と `outbox:failed` / `outbox:retry` は本文なしの失敗一覧と世代照合付き手動再投入を提供。[契約](OUTBOX.md) |
| 4 DBの汎用Outbox | 任意の `SQLJobOutbox` / `sqlOutboxSchema`、`configure` / `discardFailed` | 既存Job/OutboxOptions/Lease/Failureによる同時保存・共有容量・lease/retry/renew。明示schema/容量固定、post-lock時刻・InnoDB必須、raw byte payload、失敗世代付きrequeue/discard。任意の自動heartbeatは最大実行時間と延長失敗時の取消を提供する。明示drainで受理済み配送の完了待ち停止を選択できる。標準/任意SQLのCLIでack成功件数の上限・空poll終了を提供する。4 DB/race/16プロセスを検証。`make outbox --backend` と既存 `outbox:*` で生成・実行・管理可能。[契約](OUTBOX.md#portable-sql-job-outbox) |
| 定期実行 | `TaskScheduler.every` / `runDue` / `run`、`FakeClock` | 固定間隔の登録順実行、同一インスタンスの二重起動拒否、同一タスクの重複実行抑止、停止・キャンセル、決定的な時刻テスト。任意の `CronTaskScheduler.cron` / `runDue` / `run` で5項目cron・明示timezone・次回metadataを提供し、夏時間/うるう日・重複抑止・callback失敗/panic解除を検証。任意 `RedisLeaseStore` と `make scheduler --lease redis` で単一Redisの協調lease・standby待機・once skipを提供する。HA/fencing・実行履歴の永続化は未実装。詳細は [SCHEDULER.md](SCHEDULER.md)・[CRON.md](CRON.md)・[共有lease](REDIS_LEASES.md) |
| 認証付き機能テスト | `createTestAuthenticator<T>`、`TestClient.actingAs<T>` / `asGuest` | 明示的な callback と client ごとの主体選択。通常の認可・DI・CSRF を維持し、実 HTTP の資格情報は fake に変換しない。型・nil・並行切り替え、処理後の参照解放を検証。Cookie は保持し、主体 object は呼び出し側が所有する。[契約](TESTING.md#authenticated-requests) |
| ジョブ・送信のテスト検証 | `FakeJobQueue.assertEnqueued` / `assertNothingEnqueued`、mail / notification fake の `assertSent` / `assertNothingSent` | 条件に一致する履歴の正確な件数・未投入/未送信を Result で検証。matcher はロック外の独立 snapshot を受け取り、エラーに記録内容を含めない。HTTP → worker → 通知と fake clock による定期処理の実行例を提供。[契約](TESTING.md) |
| mail・通知 | `MailTransport` / `SMTPMailTransport` / `createHTMLMailMessage` / `HTMLMailTemplate` / `htmlMailNotificationChannel` / `MailAttachment` / `NotificationChannel`、`NotificationDispatcher`、`NotificationTemplate`、`registerNotificationJobHandler`、mail channel、両方の fake | STARTTLS 必須の SMTP 送信、名前付きチャネルの選択、`{{name}}` 形式の text テンプレート、SQL commit 後の通知ジョブ、送信履歴と一回限りの障害注入。HTML mail は UTF-8・text 代替付きの multipart/alternative に対応。HTMLMailTemplate は文脈別エスケープと入力/出力上限付きで件名・text・HTML を描画。標準 HTML 通知 channel が既存 v1 job を変更せず queue / Outbox worker の template 設定へ接続。明示 byte 列の添付、件数/容量・metadata 検証、mixed MIME/base64 と fake 履歴を提供。inline image は未実装。通知 job の同時保存と再起動後配送は SQLiteOutbox を選択可能。詳細は [NOTIFICATIONS.md](NOTIFICATIONS.md) |
| 信頼プロキシ | `Application.trustedProxies`、`Context.clientIP` | 設定の全件検証とスナップショット。IPv4 / IPv6 / CIDR、転送チェーン、無効設定は現状維持。Unix の転送 IP は無視 |
| セキュリティヘッダー | アプリ・グループの `securityHeaders` | nosniff / frame / referrer の既定値、明示 CSP / Permissions / CORP。生成アプリは標準 provider で有効化し、本文を 1 MiB に制限。notes は CSP・no-store・16 KiB の本文上限と Secure Cookie を既定化 |
| panic 時の秘密情報保護 | native recovery の dump 出力を標準で停止 | debug / release とも panic 値・リクエストヘッダー・stack ソースを出力せず、既存のエラー応答・切断時 abort と安全なアクセスログを維持 |
| request ID | アプリ・グループの `requestIDs`、`Context.requestID` | 暗号学的乱数で生成。外部 ID は既定で無視。明示的に信頼する場合も単一・ASCII・128文字以内を検証 |
| アクセスログ | `onRequestLog`、`RequestLog`、生成アプリの kinmokusei-log adapter | status・処理時間・ルート定義と登録名・ID・エラー件数を記録。入力値やエラーメッセージは含めない。Gin の自動 redirect は記録対象外 |
| 開発用 request profiler | `RequestProfiler`、`createRequestProfiler`、`Application.profileRequests` | 既定無効・明示 development のみ。有界 ring の pattern/name・status・所要時間・件数を snapshot で取得。ID・生 URL・本文・header・例外内容は保持しない。既存ログと併用し、HTTP 診断 route は追加しない。[契約](PROFILING.md) |
| 生成アプリの機能テスト | SQLite API / HTML / React で共通の class Entity・型付き入力・複数 Repository の transaction・commit 後イベント/通知。API は mail retry と定期実行も統合 | 認証・権限・CSRF・入力上限、rollback 時の hook 破棄、保存済み ID と配信保留・宛先分離を検証。React は本番 build と実 Chrome で二重 submit・応答喪失・所有者 receipt を確認。[チュートリアル](examples/feature-workflow/README.md) |
| 型付きの冪等操作 | `runIdempotent<T>`、`IdempotencyStore<T>`、`IdempotencyTransaction`、`IdempotencyOutcome<T>` | class / struct / scalar の生成結果と再送結果、入力衝突、commit 後のエラーを扱う。保存形式・原子的な claim・transaction はアプリの adapter が所有。[契約](IDEMPOTENCY.md) |
| 冪等なレポート作成の例 | SQLite / PostgreSQL / MariaDB / MySQL の共通 `ReportService.createOnce` と owner/key 永続 receipt。API の任意 header・HTML のフォームキー・React の必須 header、409 入力衝突と所有者別 GET 照会 | `runIdempotent<uint64>` を通じて Entity と同一 transaction。再送・別プロセス・再起動後も保存済み ID を返し、hook 非再実行。初回配信結果は永続化せず、通知 exactly-once は保証しない。[契約](examples/feature-workflow/README.md#durable-submission-keys) |
| receipt の保持・削除 | 保存時刻の nullable migration と `pruneReportSubmissionsBefore` | cutoff 未満の完了行を1〜1000件削除。旧行の時刻不明分を保持し、アプリの job/command が期限を指定する。[契約](examples/feature-workflow/README.md#receipt-retention) |
| profiler HTML レポート | `RequestProfiler.renderHTML` | 有効な開発 collector から一時点のサマリー・履歴表を生成。文字列エスケープ・UTF-8 置換、静的 CSS・meta CSP、script/外部読み込みなし。無効/closed は HTML を返さない。ファイル保存は呼び出し側が所有。[契約](PROFILING.md#offline-html-report) |
| 認証付き profiler HTTP inspector | `RequestProfiler.handler` と明示的な GET route | 有効な development collector・アプリの認証・実接続/Host の loopback を必須化。別サイト/曖昧 browser context を拒否。最新 snapshot を手動再読み込みし、handler に到達した診断リクエストは統計から除外、アクセスログは維持。no-store・sandbox CSP、close 後404。[契約](PROFILING.md#authenticated-loopback-http-inspector) |
| profiler の自動更新 | `RequestProfiler.handlerWithOptions`、`RequestProfileHTTPOptions` | 0で手動、2〜60秒の明示 polling。更新ごとの認証・単一 pending request・非表示タブの休止/abort・5秒 timeout。認証切れ・redirect・不正応答・close で最後の snapshot を保持して停止。固定 script の nonce CSP、履歴表の横スクロール/フォーカス維持。[契約](PROFILING.md#automatic-updates) |
| readiness | アプリ・グループの `readiness` | request Context を依存先チェックに渡す。成功 200 / 失敗 503。生成 `/health` の liveness と分離 |
| レスポンス | 型付き `json<T>`、text、status、redirect、header、cookie | `setCookie` を提供。session 管理と認証 callback は明示的な別 API |
| DTO バインディング | `bindJSON<T>` / `bindQuery<T>` / `bindURI<T>` / `bindForm<T>` | 非 nil の DTO ポインターを受け取り、エラーを返す。自動で 400 を送信しない。Gin の binding validator を使用 |
| Strict JSON | `bindJSONStrict<T>` | 未知フィールド、追加の JSON 値、末尾の不正データを拒否。重複キー・大文字小文字の照合は標準 Go JSON の動作 |
| バリデーション連携 | `validate<T>(issues)`、`km-validate v0.2.0` 連携用の実例・テスト | 非空の issue リストは 422 とともに送信し、後続処理を中断。条件付き・配列・ファイル・検索ルールは外部ライブラリの責務 |
| 型付き Request 検証 | `validatedJSONRequest` / `validatedQueryRequest` / `validatedURIRequest` / `validatedFormRequest` / `validatedUploadRequest`、`Context.uploadBytes` | binding → ルール → 成功 handler を順に実行。JSON の 400、issue の 422、フォーム失敗時の callback redirect、検証済みupload bytesのhandlerへの受け渡しを提供。ルールは `km-validate` 等を選択 |
| ボディサイズ制限 | アプリ・グループの `limitBody` | 超過はコントローラー実行前に 413。既定の制限なし。受理したボディはメモリにバッファし、読み直せる |
| キャンセル・期限 | `requestContext` / `checkCanceled`、アプリ・グループの `requestTimeout` | 親の値・キャンセル・より早い期限を維持。期限切れは未送信時に 504。協調的な処理であり、ブロッキング処理の強制停止はしない |
| 静的ファイル | アプリ・グループの `staticFiles` / `staticFile` | GET / HEAD に対応。ディレクトリ一覧は無効。SPA fallback は未実装 |
| ルート情報 | `routes()`、`Context.routeName()`、`RequestLog.routeName` | method / path / handler / name の独立した snapshot。現在のルート名を middleware・handler・ログから取得でき、生成 CLI は登録名を表示する。匿名・404/405 は空文字。[契約](ROUTES.md#route-metadata) |
| frontend 配信 | `createFrontendBundle` / `createFrontendBundleFromFS`、`FrontendBundle.index` / `serve`、`notFoundResult` | 公開 build 出力の不変 snapshot。明示 page route と既存 API に共存し、hidden / source map は除外・public symlink は拒否。ETag・HEAD・Range・条件付き応答、件数/byte 上限、同時配信を提供。[契約](FRONTEND.md) |
| ネイティブ API | `Context.native()` / `Application.native()` | Gin の Context / Engine に明示的にアクセス可能 |

## サーバーと終了処理

| 領域 | 実装済み機能 | 現在の仕様・制約 |
| --- | --- | --- |
| サーバー設定 | `ServerOptions`、`defaultServerOptions`、`app.server` | read / read-header / write / idle timeout、ヘッダーサイズ上限。無効な設定は Result エラー |
| 型付き実行設定 | `RuntimeOptions`、`defaultRuntimeOptions`、`runtimeOptionsFrom` | サーバー設定と終了猶予。値が存在する場合は空・不正値も起動エラー。未指定だけ既定値を使用 |
| 起動・手動停止 | `Server.run` / `serve` / `shutdown` / `close` / `native` | 既存 listener を利用可能。正常な `http.ErrServerClosed` は成功。閉じたサーバーは再起動できない |
| 管理された終了 | `runUntil` / `serveUntil` | Context のキャンセル後にアクティブな HTTP リクエストの完了を待つ。猶予時間を超えると強制 close し、終了エラーを返す |
| 生成アプリ・hello 例 | SIGINT / SIGTERM と 10 秒の終了猶予 | 設定済みサーバーを使用。生成アプリは起動・終了失敗時に非ゼロで終了 |
| 従来の簡易起動 | `Application.run(address)` | Gin の従来動作を維持。`ServerOptions` の既定値は適用されない |

既定の timeout は read 30 秒、read-header 5 秒、write 30 秒、idle 60 秒。
既定のヘッダー上限は Go の標準値（1 MiB）。詳細なゼロ値の意味は README を参照。
終了処理は hijack / WebSocket 接続やアプリ独自のバックグラウンドジョブを待たない。
それらの資源は provider の shutdown hook で明示的に終了できる。専用の接続・ジョブ管理 API は未実装。

## DI とアプリケーションライフサイクル

| 領域 | 実装済み機能 | 現在の仕様・制約 |
| --- | --- | --- |
| 型付き DI | `ServiceKey<T>`、`Container.register` / `ServiceRegistration<T>`、`ServiceResolver.get`。既存の `singleton` / `scoped` も維持 | `scope` で DEFAULT / REQUEST / TRANSIENT / INSTANCE を指定。明示 factory と作成済み値の登録に対応し、未登録・型違い・重複・循環・transient 経由を含む singleton の request scope 依存を拒否。自動 constructor 検出は未実装 |
| 事前検証 | `freeze`、`warmup` | 依存の宣言を検証。kernel は singleton を boot 前に構築。scoped factory の実行時エラーはリクエスト時に判明 |
| request scope | `Application.serviceScopes`、`Context.services`、`scopeFor` / `context` / `close` | リクエストの値・期限・キャンセルを渡す。並行リクエストのキャッシュを分離。終了後の解決を拒否 |
| provider | `ServiceProvider`、`Kernel.add` / `addPrepared` / `services` | 既存 provider の形を維持し、任意の prepare を起動 Context で登録可能。全 register → 全 prepare → singleton warmup → 全 boot、逆順 shutdown |
| kernel | `createKernel`、`start` / `shutdown` / `runUntil` / `serveUntil` | 起動途中の失敗でも後始末。HTTP drain と資源終了で共通の猶予を使う。起動は一度だけ |
| 生成・例 | controller / service の型付きキーと provider factory、constructor 注入の実行例 | 生成した factory の利用は明示登録。手動の組み立ても維持 |

詳細は [SERVICES.md](SERVICES.md)。scope はキャッシュを所有し、任意の資源を自動 close しない。
アプリ資源は provider、リクエスト中に取得した資源は呼び出し側が終了する。
factory・hook は Result で失敗を返す。期限を無視した hook の強制停止は行わない。

## 永続化への接続（M5 進行中）

| 領域 | 実装済み | 残る作業 |
| --- | --- | --- |
| SQL 接続 | `openSQLDatabase` / `installSQLDatabase`、型付き `SQLPoolOptions` と設定付き API、`SQLDialect` のプレースホルダー・識別子引用・単純な条件付き CRUD 文・件数集計・順序付きページング、`SQLDatabase.native` / `close` | `new --database` で SQLite / PostgreSQL / MariaDB / MySQL の接続設定・共通 SQL/GORM プール・DI・起動/終了処理を生成。GORM adapter は別モジュール |
| class Entity | `make entity` による class・値 struct・Go storage record・型付き mapper / Repository | 作成・取得・全項目更新・削除・ページング。ゼロ値更新と欠落行の再作成拒否。共通の `query().with("team")` と Context 引数不要の CRUD、nullable、明示的な複数段の関連読み込み・未読込の区別・関連先 class・非 cascade 保存に対応。`--optimistic-lock` で version を条件に更新・削除し、競合した実行スコープを rollback-only にする。関連パスは事前検証し、最大8段・64パス。注入時は request / job の Database transaction に参加 |
| 任意 ORM adapter | 既存 SQL プール上の GORM、PostgreSQL / MariaDB / MySQL / SQLite の方言、request Context、モデル・関連・ページング・GORM transaction。SQLite は Pure Go driver でも実DB検証済み | `make model --orm gorm` でタグ付き Go モデル、型付き CRUD repository、同じ名前空間の関連を生成。repository は宣言済み関連を選択して事前読み込みできる |
| SQL migration CLI | `golang-migrate` を使う `make migration`、`migrate:compile`、`migrate`、`migrate:rollback`、`migrate:status` | 番号付き up/down SQL と適用版。`--blueprint` は `.km` 内の新規テーブル定義・複合索引・複合主キーを変換し、`id` / 日時列のない中間テーブルも定義可能。`--alter` は列・単一/複合索引・外部キーの追加/削除と列・テーブル名変更をメソッドで記述。`migrate:compile --verify` で SQL を配布前照合し、`migrate --precompiled` で配布済み SQL を変更せず実行できる。型付き既定値、CLI の宣言的オプション、`make model --orm gorm --migration` も利用可能。実行には別途 `migrate` バイナリと接続 URL が必要 |
| SQL seed | `SQLSeed` / `runSQLSeedsForEnvironment` による環境選択、名前付き・順序付き・一括 transaction、`make seeder`、`db:seed`、SQLite 再実行例 | アプリがドライバー、DSN、SQL と `database/seeders/main.km` を所有。seed 履歴は持たず、再実行可能な DML が必要 |
| SQL test factory | `SQLFactory<T>`、`insertSQLFactory`、`withSQLTestFactory`、`createSQLiteTestDatabase`、`createSQLServerTestDatabase` | 型付きデータ生成・検証後の rollback、SQLite と PostgreSQL / MariaDB / MySQL の一時 DB 作成・migration 適用に対応 |
| transaction | `SQLDatabase.withTransaction` と `withRollbackTransaction`、request Context・commit / rollback・エラー伝播。後者は成功したテスト作業も rollback | 高レベル API は自動管理を標準、必要時は手動管理とする方針を確定。生成アプリの `Database.transaction` / `manualTransaction` と Entity Repository で実装。従来の native SQL / Go-model API は明示管理を維持。[設計契約](DATABASE.md#transaction-management-for-generated-applications) |
| セキュリティ監査 | `SecurityAuditor`、`SecurityEventStore`、不変の `SecurityEvent` | 固定の操作・結果と HMAC による identity/IP/correlation 参照。notes は opt-in の SQLite 保存を HTML/JSON login と再確認へ接続。保存失敗時は新規 Cookie なし、履歴は別接続・再起動でも保持。登録・password/role 変更・recovery-code 再発行・復旧先変更/削除と監査は同じ transaction。監査障害時は変更を rollback し、actor/CAS と origin 隔離を維持。通知は未実装。[契約](SECURITY_AUDIT.md) |
| パスワード方針と処理枠 | `PasswordPolicy`、`PasswordBlocklist`、`createLimitedPasswordHasher` | Unicode / byte 上限、全体一致のメモリ照合、照合先障害での保存拒否。共有 hasher の即時並行数制限と error/panic 時の解放。notes は任意のローカル corpus と四つの共通処理枠を使い、満杯時は503。既存 login は維持。[契約](PASSWORD_SECURITY.md) |
| パスワードハッシュ | 共通 `PasswordHasher` 契約と任意の PBKDF2-HMAC-SHA256 adapter | salt 付きハッシュ、定時間照合、強度設定と計算量上限、再ハッシュ判定。notes の成功ログイン時更新は元のハッシュを条件にし、並行変更を保持。パスワード変更は `PasswordChanger` と認証バージョン付きセッションで接続。登録は共通 `AccountRegistrar` と opt-in の notes API で接続。共通再設定 broker は実装済み。notes の任意 redeem API は接続済み。公開発行/配送は未接続。[仕様](AUTHENTICATION.md#password-hashing) |
| アカウントの role 変更 | 共通 `AccountRoleChanger` と `AccountRoleStore`、不変の `AccountRole` snapshot | 必須の許可判定・role 検証・版による原子的な比較更新。notes に管理者専用 API、CSRF・自己変更拒否、SQL 内の実行者権限再確認、既存セッションへの権限反映と旧 DB 移行を追加。role の種類・複数 role はアプリ所有。任意の notes 監査は role/version 更新と同時に保存。[仕様](AUTHENTICATION.md#account-roles) |
| SQLite CRUD・migration 例 | ファイル DB、request scope の repository、SQL アカウントと役割で制限した HTML / JSON 作成・一覧・取得・更新・削除、楽観的 version 照合、version 付き schema 履歴、HTTP 自己テスト | 独立した任意のサンプル。共有 SQL session・flash・再確認情報を任意の鍵設定で選択し、プロセス間・再起動後の認証と失効を検証。管理者と任意の閲覧者を環境設定から初回登録し、共通 PasswordHasher でパスワードを保存し、旧ハッシュを成功ログイン時に更新する。統一アカウント保存先、ORM は含まない。独自の migration 履歴は SQL CLI と別 |
| PostgreSQL / MariaDB / MySQL の任意の検証例 | `database/sql` ドライバー登録、方言別プレースホルダー、プール設定、生成した CRUD 文・件数集計・2ページ目・競合・rollback・キャンセル。Compose と CI 行列を用意 | PostgreSQL 14 / MariaDB 10.6・11.4 / MySQL 8.4 Community の実 DB で成功。各ドライバーは例のみに依存 |

専用 provider は起動前に ping して失敗を起動エラーとし、HTTP drain 後の shutdown で pool を閉じる。
DB を使用しないアプリには追加依存なし。詳細は [DATABASE.md](DATABASE.md)、実 DB の例は [examples/notes/README.md](examples/notes/README.md)。

SQLite は `--backend sqlite` で新規テーブル用の SQL migration pair を生成できる。
実 migration tool による適用・rollback・再適用、既定値・制約、失敗時の DDL rollback は
フレームワークを import しない独立 CLI テストで検証する。SQLite の blueprint / alter 生成は未対応。

## CLI とプロジェクト生成

| コマンド・領域 | 実装済み機能 | 現在の仕様・制約 |
| --- | --- | --- |
| `kranbelk new` | API / HTML / React プリセット、module 指定 | 既存の生成先を拒否。一時ディレクトリから完成したプロジェクトを配置 |
| 設定・ログ雛形 | `app/config.km`、`app/logging.km`、`app/providers.km`、`.env.example` | kinmokusei-env / kinmokusei-log を明示的に依存。既定値 → dotenv → プロセス → 明示上書きの設定と JSON アクセスログ |
| `kranbelk make` | controller / model / entity / seeder / job / task / request / service / middleware / migration | component は名前空間に対応し通常は上書き拒否。task はキャンセルを伝播し、未実装なら失敗する `handle(context)` を生成。migration は番号付き up/down SQL の対を生成し、`--blueprint` なら編集可能な `.km` も生成 |
| `kranbelk migrate:compile` / `migrate` / `migrate:rollback` / `migrate:status` | `.km` の SQL 化 / 未適用分の実行 / 一件戻す / 現在の版 | 実行前に blueprint を再コンパイルする。DB 実行には `golang-migrate` バイナリと別指定の接続 URL が必要。破壊的な `drop` / `force` はラップしない |
| `kranbelk db:seed --environment test` | アプリ所有の seed entrypoint に実行環境を渡す | `database/seeders/main.km` とアプリ固有の SQL ドライバー設定が必要 |
| `kranbelk make request` | JSON / query / URL-encoded form / URI の型付き class、private raw DTO、fresh storage と checked text の入力 adapter | 名前空間・型・項目数・重複を検証してから生成。必須・正規化・認可・業務ルールは明示指定。[使い方](REQUEST_VALIDATION.md#generate-a-typed-json-request) |
| `kranbelk schedule:list` | 登録順の名前・間隔・次回予定・実行中フラグを JSON 出力 | callback を実行せず、空 registry は `[]`。新規プロセスの設定情報であり、別の実行中 scheduler の参照ではない。旧 entrypoint は起動せず拒否。[契約](SCHEDULER.md#inspecting-registered-schedules) |
| `kranbelk queue:work` / `schedule:work` | 生成した worker / scheduler entrypoint をビルドして起動。`--once`、終了シグナル転送、`--shutdown-grace` | handler・queue・task の配線はアプリが所有。既定 queue はプロセス内限定。scheduler の一回実行は期限済みタスクのみ。猶予超過・二度目のシグナルは強制終了して失敗。Windows 等の転送非対応環境では子を停止して失敗 |
| model 生成 | 既定の Kinmokusei struct、`--orm gorm` の Go struct・ローカルモジュール・import 設定・CRUD repository、`--fields` の型・必須・一意・索引、`--belongs-to` / `--has-many` の関連 | 関連は同じ名前空間の規約的な外部キーに限定。`--migration --table` を指定した新規モデルでは初期 SQL migration も生成 |
| `kranbelk routes` | 生成アプリのルート一覧を表示 | 生成した main と環境変数による表示モードを使用 |
| `kranbelk test` | 型チェックと HTTP スモークテスト | 必要な GET `/`・GET `/health` と応答、404、405 を確認。追加ルートと順序変更に対応。既定の応答仕様を変える場合はテストも変更する |
| `kranbelk test --vasest` | スモーク成功後に Vasest runner を実行 | 依存ライブラリと runner は別途必要。失敗はコマンドの失敗として伝播 |
| `kranbelk build` | アプリの実行ファイルを生成、出力先指定。`--frontend` で先に asset build | frontend の失敗・キャンセル後は backend を起動しない。既定は backend のみ。ビルド全体で終了シグナル・猶予を管理 |
| `kranbelk assets:build` | `frontend/package.json` の `scripts.build` を npm で実行 | regular directory / file と1 MiB上限・JSON/非空 script を検証。tool は `KRANBELK_NPM_BINARY` で選択。依存 install は明示。成果物の配信・埋め込みは別途設定。[契約](DEVELOPMENT.md#frontend-asset-builds) |
| `kranbelk serve` | entrypoint をビルドして起動し、終了シグナル・猶予を管理。`--watch` で source の変更後に直列 build・再起動、`--frontend` で dev script を同時起動 | backend だけの再起動、失敗 build 後の編集待ち、監視範囲と byte/件数上限、独立終了時の peer 停止を提供。直接の子が共有する終了猶予。孫プロセスは各 tool が管理。[契約](DEVELOPMENT.md) |
| React プリセット | Vite / React / TypeScript、`/api` proxy、`/api/hello` 接続例、`app/frontend.km` による opt-in Bundle 配線 | `KRANBELK_FRONTEND_DIR` は process が `.env` より優先。設定なしは JSON home、空値や不正 output は起動・一覧/smoke で失敗。新規 React の `registerRoutes` は Result を返す。Node install は明示。[契約](FRONTEND.md#generated-react-applications) |
| HTML プリセット | `ViewSet`、レイアウト・page、型付き data と Result controller、named routes と JSON health | 既定 CSP は script/style なし・no-store。起動時に parse し、破損時は起動・一覧・smoke を拒否。テンプレートの配布と実行時 working directory はアプリ所有。[契約](VIEWS.md#generated-html-application) |

## テストと確認状況

2026-11-12 に notes の期限切れ復旧証明の保守コマンドを追加した。
`recovery:prune` は既存 DB の migration history と対象 table/index を照合し、writer lock 後の時刻で期限切れ reset/address proof をまとめて選び、合計件数/バッチ上限で削除する。kernel 起動・migration・設定登録は行わない。
notes 全統合、実 CLI の JSON/件数/help と8独立プロセス同時削除が成功。正確な期限境界、履歴/schema 拒否、失敗バッチ rollback・既存commit保持、writer lock 下の時刻取得、再発行証明の再設定成功と有効行/アカウント/tombstone/監査保持を検証。
本体 library は未変更で core/race/coverage は今回未再実行（直近98.2% / raw95.4%）。Chrome・外部メール・全体 suite・外部 CI は未実行。匿名発行/列挙対策・旧宛先通知は残作業。[保守](examples/notes/README.md#recovery-proof-cleanup)

2026-11-12 に所有確認の HTML フォームを接続した。
enrollment 設定/view root に連動し、段階別の body-only 入力・認証/CSRF・password/MFA と JSON 共通の admission helper/配送予算を適用する。view model に入力値を持たず、固定 PRG と no-store/no-referrer を使う。
notes 全統合（共有制限/session/8プロセス再設定を含む）と Chrome の既存再設定・新所有確認フローが成功。誤認証・不正/重複/未知 field・XSS 入力・秘密値非表示・quota共有・監査 rollback・再読込/replay を検証し、desktop1440px/mobile390px を画像確認した。
本体 library は未変更のため今回の core/race/coverage は未再実行（直近98.2% / raw95.4%）。外部メール・全体 suite・外部 CI は未実行。匿名発行/列挙対策・旧宛先通知・pending 保守は残作業。[フォーム](examples/notes/README.md#html-recovery-address-enrollment)

2026-11-12 に所有確認の認証付き JSON API と共有配送予算を追加した。
別 opt-in と固定 HTTPS 確認 URL・SMTP 設定・SQLite 共有制限/固定キーを必須化した。session/CSRF・現在の password/MFA の後、確認待ち保存前に account/宛先/全体の枠を確保する。
本体通常/raceと notes 全統合が成功（実装98.2% / raw95.4%、除外変更なし）。誤認証でメール枠を消費しないこと、同一宛先の表示名/大小文字、枠拒否時の proof 維持、失敗時の枠保持、確認継続、監査 rollback と再起動後の制限を検証。
外部メール・全体 suite・外部 CI・実ブラウザーは今回未実行。HTML・匿名発行/列挙対策・旧宛先通知・pending 保守は残作業。[API](examples/notes/README.md#authenticated-address-enrollment-api)

2026-11-12 に新規復旧先の確認待ち・所有確認 broker / mailer と notes の私的サービスを追加した。
確認前は利用中の宛先と reset proof を保持し、確定時だけ宛先・binding・proof 消費/失効・監査を同時保存する。開始/確定の両方で現在の password/MFA と認証版を確認する。
本体通常/race、ネイティブ例、notes 全統合が成功。実装98.2% / raw95.4%（除外変更なし）。再発行・別用途/別人/宛先改変拒否・監査 rollback・期限・reopen・2接続6並行の認証付き単一確定・認証直後の変更競合を検証。
外部メール・全体 suite・外部 CI・実ブラウザーは今回未実行。公開 session/CSRF/form、配送予算・旧宛先通知と pending row の保守は残作業。[契約](AUTHENTICATION.md#confirming-a-new-recovery-address)

2026-11-12 に notes の本人による復旧先削除と変更時の原子的監査を追加した。
削除 API は session/CSRF・現在の password/MFA・共有 quota/gate を要求し、target は本人に固定する。writer 内で認証版を再確認する。
宛先変更/削除・binding 更新・reset proof 失効と監査を同時保存する。migration 20–23 は既存 event の全 field と migration 履歴を保持し、移行失敗時は元に戻る。
本体の通常/race と notes 全統合が成功（実装98.2% / raw95.3%、除外変更なし）。認証/MFA・予備コード・監査失敗・credential/factor 競合・session 維持と既存8プロセス検証を確認。
外部送信・全体 suite・外部 CI・実ブラウザーは今回未実行。新規宛先の所有確認/登録認可・公開発行は残作業。[削除 API](examples/notes/README.md#remove-your-reset-address)

2026-11-12 に notes の任意 SMTP 設定と私的な復旧メール service を接続した。
明示 opt-in、無効/部分設定の起動時拒否、system trust / STARTTLS 固定、起動時未送信と caller context・終了時取消を提供する。
本体の通常/race・loopback SMTP の TLS/MIME・notes 全統合（既存8プロセス検証を含む）が成功。実装 coverage は98.2%（raw 95.3%、除外変更なし）。
実際の外部メール送信・全体 suite・外部 CI・実ブラウザーは今回未実行。所有確認と変更認可/監査、公開発行の列挙対策・配送予算は残作業。
[設定と利用方法](examples/notes/README.md#configure-private-reset-mail)

2026-11-12 に `PasswordResetMailer` と復旧先 resolver を追加した。
確認済み宛先をアプリが供給し、固定 HTTPS form URL と本文だけの token を既存 transport へ渡す。未知/未設定の宛先は発行せず、親 context/ticket より長い配送 context を作らない。
URL/宛先/UTF-8/resource 制約、snapshot、誤った主体の返却、取消/close、配送エラーの同一性・曖昧成功と再発行、期限と並行呼び出しを本体の通常/race テストで確認。
実装 coverage は98.2%（raw 95.3%）。Kinmokusei のネイティブ例と notes 全統合・既存8プロセス検証も成功。
notes の内部配送接続点では fake メール本文の token を実APIへ渡し、失敗時の proof 保持も確認した。外部送信・本番 SMTP・復旧先の所有確認/変更時失効・公開発行は追加していない。
全体 suite・外部 CI・実ブラウザーは今回未実行。[配送と運用境界](AUTHENTICATION.md#private-reset-mail-delivery)

2026-11-12 に notes の復旧 HTML を追加した。
ログイン画面の任意 link、匿名 session/CSRF、確認入力・厳密 body-only form、API 共通 quota と保存/監査を接続。
秘密入力を HTML/flash/URL へ戻さず、username のエスケープ、query/重複/未知/欠落 field の拒否、policy/CSRF/audit 障害・rollback・PRG/replay をネイティブテストで確認した。
`KRANBELK_BROWSER=1 sh scripts/test_notes.sh` が成功。既存 notes 全統合・8プロセスの単一消費と Chrome desktop/mobile の実操作を確認した。
実ブラウザーでエラー後の秘密 field が空であること、完了画面の再読込で password/audit が再更新されないこと、秘密入り URL が生成されないことも検証。
本体/CLI/共通 adapter は未変更。全体 suite・本体 race・外部 CI は今回未実行。公開発行・私的配送は残作業。
[フォーム契約とテスト手順](examples/notes/README.md#html-password-reset)

2026-11-12 に notes の永続再設定保存先と opt-in の redeem API を追加した。
migration 17–18 で既存アカウントを保持し、proof 消費・password 更新・任意の監査行を同時確定する。
匿名 session/CSRF、厳密入力、既知/未知主体の同じ拒否、再発行/replay/期限、quota/503、監査/書き込み障害時の rollback、旧 session 失効・role/MFA 保持と別接続をネイティブ例で確認した。
8プロセスの同時消費は1件成功・7件拒否となり、後続 replay と再起動後の永続状態も確認した。
notes 全統合テストと既存の共有 quota/session・logout・保守の回帰が成功。
本体・CLI・共通 adapter のソースは未変更で、全体 suite・本体 race・外部 CI・実ブラウザーは今回未実行。
公開発行/私的配送・HTML は残作業。[API と保存契約](examples/notes/README.md#redeem-a-password-reset-token)

2026-11-12 に期限付き・一回限りのパスワード再設定 broker を追加した。
256-bit token の canonical base64url、digest と subject/version/期限の結び付け、再発行・旧 proof の拒否、policy/hash/保存障害・時計/期限境界を検証。
本体の通常/race テストが成功し、実装 coverage は98.2%（raw 95.3%）。16並行 caller の単一消費を確認した。
SQLite の参照 adapter では reopen 後の利用、別2接続・12 caller のうち1件だけの成功、password 更新と proof 消費の rollback、書き込み直前の期限切れ拒否を確認。
実 PBKDF2 と PasswordPolicy を使う Kinmokusei の型チェック・実行例も成功した。
公開 API/HTML・メール配送・標準永続 adapter は未追加。全体 suite・外部 CI・実ブラウザー・他 DB の再設定は今回未実行。
[保存先の原子性契約](AUTHENTICATION.md#atomic-storage-contract)

2026-11-11 に明示 opt-in の開発用エラーページを追加した。
認証付き loopback 接続かつ HTML 優先時だけアプリが選んだ診断文を表示し、JSON・拒否・formatter 障害・close は汎用500へ戻す。
環境/constructor の制約、Accept の境界・優先順位、HTML escaping・UTF-8 置換・出力上限、元のエラー/ログ/profiler と既存応答の保持、並行 close を検証。
本体の通常/race テストとネイティブ例が成功。実装 coverage は98.2%（raw 95.2%）。
Chrome desktop/mobile で表示・XSS/秘密情報の非表示・認証切れ/close を確認し、profiler の自動更新・休止/失敗停止の回帰も成功した。
raw panic/stack の表示は追加せず、既存 recovery を維持する。全体 suite・外部 CI は今回未実行。
[開発用エラー表示の契約](DEVELOPMENT.md#authenticated-development-error-pages)

2026-11-11 に profiler の自動更新オプションを追加した。既定の手動表示・offline export は script なしを維持する。
0/2〜60秒の設定と独立コピー、応答ごとの nonce と CSP/HTML の一致、悪意あるラベルのエスケープ、更新ごとの認証と統計除外を本体で検証。
Chrome の実 HTTP で最新表示・非表示タブの休止と pending abort・同時更新抑止・通信失敗/不正 HTML/timeout・認証切れ・redirect/別ページ・close 後の停止を確認。
desktop/mobile の表示と、更新後の横スクロール/フォーカスの維持も検証した。
本体の通常/race テストと Kinmokusei 実行例が成功し、実装 coverage は98.2%（raw 95.2%）。
検証範囲はローカルの対象テスト。全体 suite・外部 CI は今回未実行。開発用例外ページ・SQL/CPU 計測は残作業。
[自動更新の契約](PROFILING.md#automatic-updates)

2026-11-11 に認証付き・loopback 限定の profiler HTTP inspector を追加した。
実ソケット接続元と Host、Origin / Fetch Metadata、GET、collector の有効状態を照合する。
外部接続・転送ヘッダー偽装・Host 不一致・重複/外部 origin・認証失敗・キャンセル・close を検証。
実 HTTP で最新 snapshot の表示と診断アクセスの統計除外、既存ログの維持、no-store/CSP と CORS/validator 除去を確認した。
本体の通常/race テストと Kinmokusei の型チェック・実行例が成功。実装 coverage は98.2%（raw 95.2%）。
検証はローカルの対象テストで、全体 suite・外部 CI・実ブラウザーは今回未実行。
自動更新・開発用例外ページ・SQL/CPU 計測は残作業。[公開契約](PROFILING.md#authenticated-loopback-http-inspector)

2026-11-11 に `runIdempotent<T>` を追加し、レポート作成を共通 API へ接続した。
型付き store の claim / load / complete を一つの自動 transaction で扱い、再送時は業務処理を実行しない。
入力衝突、nil 結果、不正な transaction callback、rollback/cleanup エラー、commit 後の配信失敗を検証した。
class と struct は Kinmokusei のネイティブ fixture で型チェック・実行を確認。
本体の通常テストと race 検証が成功し、実装 coverage は98.2%（raw 95.2%）。
SQLite API/HTML/React、React の本番 build・client/HTTP、および PostgreSQL 14.24・MariaDB 10.6.23・MySQL 8.4.11 の
同時送信・再起動・保持削除の回帰テストも成功した。外部 CI・全体 suite・実ブラウザーは今回の検証範囲外。
[型付き冪等操作の契約](IDEMPOTENCY.md)

2026-11-11 に操作 receipt の保存時刻と保持・削除 API を追加した。
`pruneReportSubmissionsBefore` はアプリ指定の cutoff 未満にある完了 receipt を1〜1000件ずつ削除する。
保存時刻を Entity と同じ transaction で記録し、nullable な追加 migration により既存 receipt の照会・再送を維持する。
時刻不明の旧行は保持する方針とし、アプリの job/command から保持期間と実行間隔を指定できる。
SQLite、PostgreSQL 14.24、MariaDB 10.6.23、MySQL 8.4.11 の生成 React HTTP 経路で移行と削除を検証した。
期限境界・件数制限・旧行と新行の保持、2プロセス並行削除と新規作成、削除後のキー再利用が成功。
レポート/監査行の保持と event/job 非追加も確認した。MySQL 系は `clientFoundRows=true` を使用。
SQLite API/HTML 機能テスト、React の本番 build・client/HTTP・再起動の回帰も成功。
検証範囲はローカルの対象テスト。後続の共通 API への接続は上記を参照。
[保持・削除の契約](examples/feature-workflow/README.md#receipt-retention)

2026-11-11 に永続操作キーの共通リポジトリを PostgreSQL・MariaDB・MySQL に対応させた。
設定済み GORM 接続から SQL dialect を選び、receipt と Entity を同じ transaction で保存する。
MySQL 系は重複キー時の行ロックと受付トークンで今回の insert を判定し、大小文字を区別する binary key を使用する。
PostgreSQL 14.24、MariaDB 10.6.23、MySQL 8.4.11 で生成 React アプリの HTTP テストが成功。
MariaDB・MySQL は `clientFoundRows=true` で検証した。2プロセス同時送信10件で作成1件、入力衝突409、
Unicode title・大小文字の主体/key 分離・rollback 後のキー再利用・再起動後の同じIDと hook 非再実行を確認した。
SQLite の API/HTML 機能テスト、React 本番 build・client/HTTP・永続化テストも成功。
汎用 API と receipt の保持・削除規約は残作業。外部 CI・全体 suite・race は今回の検証範囲外。
[DB 別の migration とテスト手順](examples/feature-workflow/README.md#durable-submission-keys)

2026-11-11 に SQLite の永続操作キーを bearer API と HTML フォームにも展開した。
API は有効な `Idempotency-Key` の指定時に `createOnce` を使い、キーなしの従来動作・数値 JSON ID を維持する。
空/不正キーは400となり keyless 作成へ迂回しない。同じ入力の replay は200/unknown、入力違いは409。
認証・権限付きの結果照会は保存済み ID を返し、他の主体のキーは404。各 API route は no-store とした。
HTML は初回 GET でランダムキー付き URL に303し、URL と hidden body field の一意な一致を要求する。
`createOnce` の再送は保存済み receipt に303、入力違いは固定409画面から結果確認へ案内する。
pending URL の GET は所有者の保存済み結果へ戻り、他者/missing key では本人のフォームを表示して ID/title を漏らさない。
検証 feedback は session とキーで分け、同じ session の複数タブでも混ざらず一度だけ消費する。
CSRF は保存済み replay でも必要。欠落・重複・query-only・不一致キーの400、rollback/key 再利用、
post-commit queue/flash 障害時の replay/GET、DB 障害・logout・event/job 非再実行を検証した。
Kinmokusei v0.4.11 / Go 1.26.10 で API / HTML の生成・source check/build・機能テストが成功。
React も本番 TypeScript/Vite build、client/HTTP と2プロセス同時実行・再起動テストが成功した。
core / CLI generator / adapter と React の画面/API は変更なし。全体 suite・race・ブラウザー・外部 CI は今回は未実行。
SQL backend の拡充、汎用 response replay と receipt 保持規約の API 化は残作業。
[API の契約](examples/feature-workflow/README.md#bearer-api-submission-keys)と
[HTML の手順](examples/feature-workflow/README.md#html-forms-and-owned-receipts)を参照。

2026-11-10 に React / SQLite の作成処理へ永続的な操作キーと結果照会を追加した。
`ReportService.createOnce` が receipt・Report・ReportAudit を同じ管理 transaction で保存する。
同じ主体/key と正規化済み title の再送は200と保存済み文字列 ID、異なる入力は409を返し、hook を再実行しない。
初回は従来どおり201/queued または202/pending。再送・結果照会は delivery を unknown として扱う。
画面は POST 前に pending key を URL に保持し、結果不明時は GET のみで確認・再読込から復旧する。
操作キー header の個数・文字種・長さ、CSRF/認可、所有者分離、rollback 後のキー再利用を確認した。
Kinmokusei v0.4.11 / Go 1.26.10、Node v23.3.0 で React の生成・check/build、本番 frontend build、
クライアント/HTTP、2プロセス同時実行・再起動テストと Chrome E2E が成功。
同一 DB への同時送信10件は作成1件・再送9件。同じキーで異なる入力の競合は201/409となった。
queue 障害後の再送も保存済み ID を返し、再起動後の replay/GET で event/queue が増えないことを確認した。
Chrome では同じキーの POST 応答を通信再送分も含めて破棄し、作成/hook が重複せず GET と pending URL reload で復旧。
結果確認 UI・mobile screenshot も確認し、API/HTML 既存機能テストも成功した。
これは SQLite 向けのアプリケーション例であり、既存 API/HTML の自動変更・他 backend・汎用 response replay は対象外。
receipt の自動期限/削除はなく、通知の永続配信は引き続き Outbox 等が必要。
core / CLI generator / adapter は変更なし。全体 suite・race・外部 CI は今回は未実行。
[キーと復旧の契約](examples/feature-workflow/README.md#durable-submission-keys)を参照。

2026-11-10 に React / SQLite の生成アプリへ共通 `ReportService` を接続した。
cookie 認証付き JSON/CSRF、uint64 の文字列 ID、所有者確認付き receipt、配信保留表示と
二重 submit・保存結果不明時の画面からの再送抑止を実装した。API/HTML と Entity transaction・入力ルールを共有する。
Kinmokusei v0.4.11 / Go 1.26.10、Node v23.3.0 で依存取得・TypeScript/Vite 本番 build、
クライアント単体・生成 HTTP 機能テスト、実 Chrome の E2E が成功した。
CSRF/権限・入力上限・rollback・宛先分離・logout と SQL/private 値の非露出を確認。
ブラウザーでは title の text 表示、二重 submit、receipt reload、queue 障害、worker を確認し、
commit 後に proxy が応答を破棄した場合も保存が1回で画面から再送されないことを検証した。
アプリの fetch と proxy の POST 回数を区別した。応答ヘッダー前の切断では Chrome が通信を再送することを確認。
アプリの fetch は1回で、二重 submit・receipt reload・結果不明後の操作で増えない。
通信再送の重複 insert はこの例の title 一意制約で rollback されるが、一般的な作成の冪等性は未実装。
desktop / 390px の screenshot も確認。React mode は `KRANBELK_FRONTEND=1` の標準 suite に接続し、
Chrome は `KRANBELK_BROWSER=1` の opt-in とした。今回は標準 suite 全体・race・外部 CI は再実行していない。
core / generator / adapter は変更していない。shell/JavaScript 構文・branch-flow self-test・空白/文書検証も成功。
page 内の送信ガードは server idempotency や永続配信の代替ではない。
[手順とテストの範囲](examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json)を参照。

2026-11-09 に生成 HTML / SQLite アプリの認証付きフォームから保存・通知までを接続した。
API と `ReportService`・Repository・title の正規化/検証を共有し、cookie session と CSRF、入力の一度限りの復元、
保存後の redirect、DB 所有者照合付き receipt を実装した。認証主体は一つに保ち、session subject と照合する。
他者/missing record の 404、DB 障害の汎用500、SQL rollback 時の hook 破棄、commit 後の配信保留、
flash 障害時も保存済み ID を保持すること、別 session・logout・worker の宛先分離を確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で API / HTML 両モードの生成・check/build・機能テスト、process 出力の private 値/SQL 非露出が成功。
HTML mode を標準 suite に追加した。今回は標準テスト全体・race・ブラウザー・外部 CI は再実行していない。
core / CLI generator / adapter の変更はない。fixture の session 発行 route と insecure cookie は test entrypoint だけに置く。

2026-11-09 に `make request --source json|query|form|uri` を追加した。
既定 JSON と `generateRequest` API を維持し、入力元を選んだ fresh scalar adapter を生成する。
query/form の宣言済み field の複数値、数値 range・変換失敗・非有限 float・不正 text を拒否し、body/query/path の値を混ぜない。
URL-encoded form の POST/PUT/PATCH、Content-Type・body limit、CSRF middleware との併用を確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で source check、既定 JSON と各 source の生成 fixture、CLI の通常/race、generator 全体の通常/race が成功。
generator coverage は 92.1%。今回は関連 suite のみ実行し、標準テスト全体と外部 CI は再実行していない。core / adapter は変更していない。

2026-11-08 に `make request --fields` を追加した。
名前空間付き class と scalar JSON adapter を生成し、raw storage を request ごとに割り当て、decoded text を checked string に変換する。
JSON の型・数値範囲・未知 field・余分な値・本文上限と、アプリの 422 ルールを分離し、入力値を暗黙に正規化しない。
生成 request を SQLite の「認証→保存→通知」実用例に接続し、既存の title 正規化・rollback・配信保留・worker/定期実行を維持した。
Kinmokusei v0.4.11 / Go 1.26.10 で source check、生成 request fixture、CLI の通常/race、generator 全体の通常/race、
SQLite 実用例が成功。generator coverage は 91.9%。名前・schema 上限・重複・既存ファイル保持・明示上書きも確認した。
新規 suite を標準テストへ接続したが、今回は標準テスト全体・外部 CI は再実行していない。core / adapter の変更はない。

2026-11-08 に `new --preset html` を追加した。
レイアウトと page、型付き data・Result controller、名前付き home/greeting と JSON health を生成する。
script/style を使わない CSP、no-store、標準 provider の security headers とログを適用する。
ViewSet の起動時 snapshot、入力値の HTML エスケープ、template 欠落・構文不正時の起動/一覧/smoke の失敗を確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で source check、生成 HTML fixture・CLI・実 HTTP の通常/race、
既存 React プリセットの通常/race 回帰、generator の通常/race が成功。generator coverage は 91.5%。
全プリセットと全 DB 選択の生成を unit suite で確認し、HTML suite を標準テストに接続した。
今回は関連 suite を実行し、標準テスト全体・外部 CI・ブラウザー描画は再実行していない。
HTML の認証から保存・通知までの一連のチュートリアルは未実装。

2026-11-08 に `TaskScheduler.snapshot` と `schedule:list` を追加した。
callback を含まない metadata を登録順にコピーし、一覧取得では clock・タスク・次回時刻・登録可否を変更しない。
新規 CLI プロセスの登録情報を JSON 出力し、旧 entrypoint の誤起動と継承された work/list 設定の混同を防ぐ。
Kinmokusei v0.4.11 / Go 1.26.10 で source check、scheduler 実行例、core / background CLI / generator の通常・race が成功。
core 実装 coverage 98.2%・raw 95.2%・generator 91.5%。空/期限済み一覧、callback 内からの取得、独立コピー、
並行登録・参照、処理失敗後の状態、旧形式・不正設定・build 失敗を検証した。
今回は関連 suite を実行し、標準テスト全体・外部 CI は再実行していない。

2026-11-08 に `kranbelk make task` を追加した。
名前空間付きの class とキャンセル・期限切れを保持する `handle(context)` を生成し、
`scheduler.every` への明示登録から `schedule:work` まで接続する。
未実装時の失敗、期限前の非実行・期限後の一回実行、処理失敗の CLI への伝播、
不正名の拒否・既存実装の保持・明示上書きを生成アプリで確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で source check、background CLI と generator の通常/race が成功。
generator coverage は 91.5%。今回は core / SQL adapter の変更がなく、標準テスト全体は再実行していない。

2026-11-08 に生成 SQLite API の [機能テストとチュートリアル](examples/feature-workflow/README.md)を追加した。
標準 provider と注入された class Entity Repository を使い、認証・型付き入力から保存・イベント・通知ジョブ・worker・定期実行を接続する。
複数 Entity の途中失敗は全 rollback と hook 破棄、commit 後の enqueue 失敗は保存済み ID と配信保留で区別する。
メモリ queue の永続配信保証は追加していない。GORM adapter は SQL エラートレースを含む既定ログを無効にし、必要時の明示 session logger を維持する。
通常・race の adapter テストと生成アプリの実行で、失敗した SQL と入力値が既定出力に出ないことを確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で、SQLite・race・実 npm fixture を有効にした標準テストを、
検証コマンドを変更せず前後半に分けて全実行し、両方終了コード0。
core 実装 coverage 98.1%・raw 95.1%・generator 91.5%。adapter の通常・race・CGOなし、
branch-flow self-test、整形・文書検証も成功した。生成 React/Vite の本番 build と外部 CI は未実行。

2026-11-08 に `RequestProfiler.renderHTML` のオフライン HTML レポートを追加した。
有効な development collector だけから一時点の履歴・失敗件数・最大所要時間を表示し、
無効/closed は HTML を返さない。静的 CSS、meta CSP、referrer policy とし、
JavaScript・外部読み込み・HTTP 診断 route を追加しない。表示値はエスケープし、
不正 UTF-8 を置換しても元の metadata は変更しない。HTML/ファイルの寿命は呼び出し側が所有する。
DOM 解析でタグ/属性への注入拒否、最大 duration/count、4096行・20 MiB 未満の出力、
clear/close 後の既存出力保持、並行生成と HTTP の秘密情報非反映を確認した。
実行例に明示 stdout 出力を追加し、headless Chrome の1440/390幅で描画を確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で独立 core 通常/race と実行例が成功。
SQLite・race・実 npm fixture を有効にした標準構成を、検証内容を変えずに
前後半で全実行し、両方終了コード0。core 実装 coverage 98.2%・raw 95.2%・
generator 91.5%。branch-flow self-test、Go 整形・文書検証も成功した。
Chrome は静的レポート表示の確認で、ログイン/React E2E・生成 React/Vite build・外部 CI は未実行。
ライブ inspector、debug error 表示、SQL/CPU 計測は残作業。
[使い方と保存時の契約](PROFILING.md#offline-html-report)

2026-11-08 に開発用 `RequestProfiler` / `Application.profileRequests` を追加した。
既定無効・明示 development のみとし、1–4096件の ring に静的 route/name、status、
所要時間・byte/エラー件数とキャンセル種別を保持する。ID・生 URL・本文・header・
例外内容は保持せず、HTTP 診断 route や debug error 表示は追加しない。
32/512/128 byte の metadata 上限、共有 backing storage を残さない文字列コピー、
snapshot 分離・上書き順序・clear/close・32 並行アクセスを検証した。
constructor の安全側動作、設定のコピー、ログ併用、error/panic/abort/404/405、
redirect の対象外と期限/キャンセルの区別を確認し、Kinmokusei の実行例も追加した。
Kinmokusei v0.4.11 / Go 1.26.10 で独立 core 通常/race と実行例が成功。
SQLite・race・実 npm fixture を有効にした標準テスト構成を、検証内容を変えずに
前後半で分割実行し、両方終了コード0。core 実装 coverage 98.1%・raw 95.1%・
generator 91.5%。branch-flow self-test、shell 構文、Go 整形、文書検証も成功した。
環境ラベルと metadata の公開はアプリ所有。profiler UI・SQL/CPU 計測は未実装。
ローカル HTTP / fixture の結果で、実ブラウザー・生成 React/Vite build・外部 CI は未実行。
[使い方と保持範囲](PROFILING.md)

2026-11-07 に `TestClient.actingAs<T>` / `asGuest` と明示的な
`createTestAuthenticator<T>` を追加した。通常の認証・認可・request scope DI を通し、
client ごとの主体、処理中の選択 snapshot、32 並行 request / 切り替えを検証した。
型・名前・nil / typed nil・ゼロ値・verified/raw text の区別、Cookie の保持、
キャンセル・不正/期限切れ context、応答/エラー/panic 後の参照解放も確認した。
実 HTTP の header / Cookie で偽装できず、実 verifier を置き換えない。
CSRF・本文上限・scope 終了を維持し、認証 → DI → job → worker → 通知と
fake clock の実行例を拡張した。主体 object は deep copy せず呼び出し側が所有する。
Kinmokusei v0.4.11 / Go 1.26.10 で独立 core の通常/race と更新例が成功。
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh` は
末尾の React 生成付近で143終了した。前段の成功と、残りの React 区間の分割再実行で
終了コード0を確認した。core 実装 coverage 98.1%・raw 95.1%・generator 91.5%。
branch-flow self-test、Go 整形、文書のリンク・空白検証も成功した。
ローカル HTTP / fixture の結果で、実ブラウザー・生成 React/Vite build・外部 CI は未実行。
[使い方と境界](TESTING.md#authenticated-requests)

2026-11-07 に `serve --frontend` / `serve --watch --frontend` を追加した。
共通の frontend metadata 検証で regular directory / file、1 MiB 上限、非空の
`scripts.dev` を確認し、project root で解決した npm executable を frontend で実行する。
watch 中の backend 再起動・build 失敗からの回復では frontend を維持し、
独立終了・起動失敗・build 中の frontend 終了は peer の停止と失敗伝播に接続した。
終了シグナルを全 child に先に送り、一つの終了猶予と二度目のシグナルを共有する。
子の回収、独立エラーと cleanup エラーの保持、metadata 内容の非反映を検証した。
実コンパイラの生成 API と HTTP/proxy frontend fixture の同時応答・再起動も成功。
Kinmokusei v0.4.11 / Go 1.26.10 で独立 watch の通常/race と
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh` が終了コード0。
core 実装 coverage 98.1%・raw 95.2%・generator 91.5%。branch-flow self-test、
shell 構文、Go 整形と文書のリンク・空白検証も成功した。
直接の子を管理し、孫プロセスの終了は各 tool が所有する。実 npm は asset build fixture のみ。
Vite 本体の開発サーバー・生成 React/Vite build・実ブラウザー・外部 CI は未実行。
[起動方法と終了時の契約](DEVELOPMENT.md#frontend-development-server)

2026-11-07 に新規 React プリセットへ `app/frontend.km` と opt-in の Bundle 配線を追加した。
`KRANBELK_FRONTEND_DIR` の `.env` → process の優先順位、未設定時の JSON home、
コメントだけの `.env.example` では無効のまま、空値・不正設定の拒否を検証した。
React の `registerRoutes` は Result を返し、main・provider boot・一覧・smoke に失敗を伝播する。
CLI の `routes` / `test` はビルド済み entrypoint を元の作業 directory から実行し、
`.env` だけでの有効化・不正 output の失敗も検証した。API preset の void 登録は維持する。
実 HTTP の画面・asset・API・404 と request ID、アプリ間の snapshot 分離、
不正 output で listen 前に終了し設定 path を反映しないことを確認した。
Kinmokusei v0.4.11 / Go 1.26.10 で
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh` が終了コード0。
core 実装 coverage 98.1%・raw 95.2%・generator 91.5%。branch-flow self-test、
shell 構文、Go 整形、文書のリンク・空白検証も成功した。
ローカル HTTP / fixture の結果であり、実ブラウザー・生成 React/Vite 本体 build・外部 CI は未実行。
[設定と導入方法](FRONTEND.md#generated-react-applications)

2026-11-07 に FrontendBundle の directory / FS factory と `index` / `serve`、
`Application.notFoundResult` を追加した。公開 build 出力を起動時に読み込み、
hidden / map 除外・public symlink 拒否・byte/件数上限を持つ不変 snapshot で配信する。
明示 page route と API の共存、ETag・HEAD・Range・条件付き応答、入力変更後の保持、
64 並行 reader、read/open/stat/close/traversal の失敗と Result fallback のエラー処理を検証。
HTML/JS/API の Kinmokusei 実行例も追加した。
Go 1.26.10 で `KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
が終了コード0。core 実装 coverage 98.1%・raw 95.2%・generator 91.4%。独立 core/race、
実行例、branch-flow self-test、shell 構文、Go 整形と文書検証も成功。
公開ファイルの読み込み中は入力 FS を変更しない契約とし、既存 Bundle の再読み込みは行わない。
ローカル HTTP / fixture の結果であり、実ブラウザー・生成 React/Vite 本体 build・外部 CI は未実行。
[使い方と契約](FRONTEND.md)

2026-11-07 に `assets:build` と `build --frontend` を追加した。1 MiB上限付きの
package.json / 非空 build script 検証、frontend 作業 directory、相対 tool path の
解決、frontend 成功後だけ backend を build する順序を実装。終了シグナルを
sequence 全体で共有し、失敗・ステップ切り替え時のキャンセル・強制停止と元の
エラー保持を検証した。既定の backend build も猶予付きのプロセス管理を利用する。
Go 1.26.10 で `KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
が終了コード0。core 実装 coverage 98.1%・raw 95.2%・generator 91.4%。独立した
assets の通常/race・実 npm fixture、branch-flow self-test、shell 構文・Go 整形と
文書検証も成功。実 npm fixture は依存追加なしの小さな Node build を検証した。
生成 React の依存取得・TypeScript/Vite 本体の build と外部 CI は今回未実行。
任意の frontend 検証フローは `build --frontend` を使う。[契約](DEVELOPMENT.md#frontend-asset-builds)

2026-11-07 に `kranbelk serve --watch` を追加した。source の内容 hash と明示した
監視範囲・件数/byte 上限、保存の集約、旧アプリ終了後の直列 build と再起動を実装。
初回/再 build 失敗後の編集待ち、build 中の変更による古い結果の抑止、終了猶予・
2回目のシグナル・独立した終了エラーの保持を確認した。実コンパイラで生成 HTTP
アプリの応答切り替えを検証し、watch 本体も race 計測した subprocess で確認した。
Go 1.26.10 で `KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード0、
core 実装 coverage 98.1%・raw 95.2%・generator 91.4%。watch の独立テスト、
branch-flow self-test、shell 構文、Go 整形と文書のリンク・空白検証も成功。
ローカル結果であり、外部 CI の成功とは扱わない。[使い方と制約](DEVELOPMENT.md)

2026-11-06 に queue / mail / notification fake の条件付き件数・未投入/未送信を
Result で検証する helper を追加した。matcher は独立 snapshot をロック外で受け取り、
履歴の変更・再参照・実行中の追加入力・panic と32並行 writer/assertion を検証した。
不一致は件数のみを返し、宛先・本文・payload を出力しない。HTTP → worker → 通知と
fake clock による定期処理の source 実用例を追加し、標準テストへ接続した。
Go 1.26.10 で `KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード0、
実装 coverage 98.1%・raw 95.2%・generator 91.4%。branch-flow self-test、shell 構文、
Go 整形と変更文書のリンク・空白検証も成功。ローカルの検証結果であり、外部 CI の成功とは扱わない。
[使い方と履歴の契約](TESTING.md)

2026-11-05 に名前付きルートの metadata を一覧・Context・アクセスログへ接続した。
`Route.name`・`Context.routeName()`・`RequestLog.routeName`、生成 CLI の登録名表示、
生成 JSON ログの `route_name` を実装。method ごとの区別、匿名・404/405 の空文字、
中断・エラー・panic 時の名前保持、入力値との分離、snapshot とアプリ間の独立、
64 並行 request を検証した。実行可能な source 例、生成 CLI と実 JSON ログも成功。
Go 1.26.10 で `KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード0、
実装 coverage 98.1%・raw 95.2%・generator 91.4%。branch-flow self-test、shell 構文と
変更文書のリンク・空白検証も成功。ローカルの検証結果であり、外部 CI の成功とは扱わない。

2026-11-05 に名前付きルートの終端 catch-all を `urlFor` / `urlForQuery` に接続し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.2%、ジェネレーター 91.4%。
個別のコア/race と名前付きルートの source 実用例も成功。階層ごとの escape、通常/group 変数との混在、
native の先頭 `/`、空の root と末尾 `/`、Unicode/予約文字/raw byte と literal percent の往復を確認。
終端以外・重複・部分 wildcard、dot/空の内部区間・連続先頭 slash・backslash/ASCII control を拒否する。
64区間・先頭の任意 slash を除く4096 byte・escape 後8192 byte の境界と、最大長の native 値からの再生成を検証した。
query 合成、実 HTTP/redirect、root URI の authority 分離、64並行生成と値の非反映も確認。
既存 notes・共有 cache・Outbox/CLI/race・Entity/Repository・lifecycle・React プリセット smoke、
branch-flow self-test、Go 整形・空白・文書リンクも成功。対象は URL 生成であり、受信パスやファイルの
認可・resource key 検証はアプリ所有。外部 CI・実ブラウザー・frontend build・外部配送は未実行。

2026-11-04 に `urlForQuery` と `Context.queryAll` を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.1%、ジェネレーター 91.4%。
個別のコア/race と名前付きルートの source 実用例も成功。path/query の分離、安定したキー順と
繰り返し値の順序、空値/省略、literal の bracket key と非UTF-8 protocol byte の往復を確認した。
128 key / 512 value、key/value の byte 上限と encoded query 8192 byte の境界、escape による
展開と ASCII control 拒否、query エラーへの値の非反映、既存 route/path 検証の保持を検証した。
実 HTTP と redirect、64並行 URL 生成、queryAll の配列分離と32並行 request、単一値 API の保持も確認。
既存 notes・共有 cache・Outbox/CLI/race・Entity/Repository・lifecycle・React プリセット smoke、
branch-flow self-test、Go 整形・空白・文書リンクも成功。入力の domain 検証と受信時の上限は別途選ぶ。
外部 CI・実ブラウザー・frontend build・外部配送は未実行。

2026-11-04 に `SQLiteJobOutbox.renew` と writer lock 後の所有権時刻判定を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.1%、ジェネレーター 91.4%。
個別のコア/race と CGO なしの Outbox 実用例も成功。現在の有効な所有者だけが延長でき、
token・試行回数と保存済み job を保つこと、期限の加算/短縮を避けることを検証した。
旧期限を過ぎても再取得されず、期限切れ・古い所有者・pending/failed/完了済みは延長できない。
WAL/通常 journal の別接続32並行 renew と ack 競合、claim/ack/retry/renew の writer 待機中の
期限切れ・キャンセル、破損行・SQL障害・抑止された更新の rollback も確認した。
既存 notes・共有 cache・CLI/race・Entity/Repository・lifecycle・React プリセット smoke、
branch-flow self-test、Go 整形・空白・文書リンクも成功。schema 変更は不要。
明示 claim を使う custom worker 向けで、自動 heartbeat は含まず、標準配送の context deadline は維持する。
ジョブ全体の期限・配送先 idempotency はアプリ所有。外部 CI・実ブラウザー・frontend build・外部配送は未実行。

2026-11-04 に `SQLiteCacheStore` と既存 `CacheStore` への共有キャッシュ adapter を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.1%、ジェネレーター 91.4%。
個別のコア/race と CGO なしの共有 cache 実用例も成功。明示 schema・容量設定の照合、
TTL 境界・時刻/期限の上限、名前空間/キーの byte 一致、空文字と欠落、JSON helper を検証した。
WAL/通常 journal の別接続で共有上限と上限到達後の更新を確認し、16プロセスの競合では
5件の容量を超えず、別プロセスの HTTP で読み出し/削除できた。read-only hit、再オープン後の保持、
writer lock 後の時刻取得、キャンセル時の非変更、設定/データ破損・SQL障害・抑止された保存/削除も確認。
wrapper の close は共有行と借用した pool を保持する。既存 notes・CLI/race・Entity/Repository・
lifecycle・React プリセット smoke、branch-flow self-test、Go 整形・shell 構文・空白・文書リンクも成功。
CI に CGO なしのプロセス間検証を追加した。外部 CI・実ブラウザー・frontend build・外部配送は未実行。
対象 backend は SQLite で、物理容量・時計同期・同一ファイルの business write 後の cache 更新はアプリ所有。

2026-11-04 に `app.allowedHosts` / `app.handler` と `TestClient.forHost` を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.1%、ジェネレーター 91.4%。
個別のコア/race と HTTP policy 例も成功。DNS/IP/ポートの正規化・境界と不正値の拒否、
設定 snapshot・失敗時の設定保持、事前に作成した handler/server への起動設定の反映を検証した。
転送 header・別 URL authority の偽装拒否、redirect / 404 / 405 / HEAD より前の固定400、
本文非読み取り・callback 非実行、Cookie のホスト分離、64並行 request と実 HTTP / Kernel も確認した。
既存 notes・CLI/race・Entity/Repository・lifecycle・React プリセット smoke、branch-flow self-test、
Go 整形・空白・文書リンク確認も成功。設定は起動時の opt-in であり、native Gin engine の
直接起動は対象外。外部 CI・実ブラウザー・frontend build・外部配送は未実行。

2026-11-03 に `originProtection` と Origin / Referer / Fetch Metadata の確認を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.0%、ジェネレーター 91.4%。
個別のコア/race と HTTP policy 例も成功。Origin 優先・Referer fallback、欠落時の方針、
未知/重複 header・opaque origin・部分一致/Host/forwarding 偽装の拒否、設定 snapshot を検証した。
本文非読み取り、safe method / app/group/fallback scope、Vary と CORS・CSRF 連携、
キャンセル/確定済み応答、64並行 request と実 HTTP も確認した。既存 notes・CLI/race・
Entity/Repository・lifecycle・React プリセット smoke、branch-flow self-test、Go 整形・
空白・文書リンク確認も成功。送信元 header は認証や token の代替とせず、safe read の
resource isolation は対象外とする。外部 CI・実ブラウザー・frontend build・外部配送は未実行。

2026-11-03 に構造化 CSP / request nonce / report-only を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 95.0%、ジェネレーター 91.4%。
個別のコア/race と View 実行例も成功。directive と nonce を含む header 上限、injection・
固定 nonce・不正な selector/state の拒否、設定 snapshot、64並行 request の nonce 分離と
複数 policy 間の共有、404/405・エラー・preflight・キャンセル/確定済み応答を検証した。
ViewSet の明示的な nonce 束縛・入力 escaping・no-store 再適用と不正 state 時の出力破棄、
実 HTTP header と生成アプリの CSP opt-in 維持も確認した。既存 notes・CLI/race・
Entity/Repository・lifecycle・React プリセット smoke、branch-flow self-test、Go 整形・
空白・文書リンク確認も成功。source の意味・browser 対応と report collector はアプリ所有。
ローカル検証であり、外部 CI・実ブラウザーでの CSP 執行・frontend build・外部配送は実行していない。

2026-11-03 に `csrfMultipart` と本文/part 上限付き token 検証を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.9%、ジェネレーター 91.4%。
個別のコア/race と CSRF 実行例も成功。重複/file/transfer-encoded token、壊れた MIME、
本文・part 上限、既存 form cache、読み取り障害・キャンセルと確定済み応答を検証した。
検証時の一時ファイル非作成、binary 本文の復元と upload / form 連携、別 session 拒否、
32並行 request、実 HTTP の chunked upload と外側の本文上限413も確認した。
既存 notes・CLI/race・Entity/Repository・lifecycle・React プリセット smoke、branch-flow
self-test、Go 整形・空白・文書リンク確認も成功。header token 時は本文を読み取らず、
総本文上限・per-file 検証と並行 upload の予算はアプリが別途設定する。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に opt-in の `app.hsts` / `group.hsts` を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.9%、ジェネレーター 91.4%。
個別のコア/race テストも成功し、実 HTTP/TLS サーバー、IPv4/IPv6/mapped peer、
独立した proxy 信頼、曖昧な scheme 拒否、Unix/typed-nil metadata、設定 snapshot、
0秒の解除・subdomain/preload 制約、404/405・障害・preflight と並行 request 分離を検証した。
生成アプリの本文上限と HSTS opt-in 維持、既存 notes・CLI/race・Entity/Repository・
lifecycle・React プリセット smoke も成功。branch-flow self-test、Go 整形・shell 構文、
空白・文書リンクも確認した。TLS・redirect・domain preload 登録は deployment 所有とする。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に SQL session の `pruneBatch` と notes の `sessions:prune` を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.8%、ジェネレーター 91.4%。
最終版の notes と SQLite・PostgreSQL 17・MariaDB 11.4・MySQL 8.4 の SQL session 統合も成功。
サーバー DB は専用の使い捨てコンテナで検証し、終了後に削除した。
削除件数と実行回数の上限、有効行保持、壊れた付随 JSON、並行削除、鍵・schema・context の拒否を検証した。
notes は管理者資格情報なしの独立プロセス実行、JSON 件数、既存設定・migration 履歴の保持、
パスのエスケープ、未存在 DB の作成拒否と途中失敗後のバッチ確定を確認した。
利用者向けスクリプトの `prune --help`、branch-flow self-test、shell 構文・空白・文書リンク確認も成功。
削除件数は走査時間・保存総件数を制限しない。定期実行はアプリ所有とする。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に `SessionRevocationStore` / `SessionRevoker` と notes の全端末 logout を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.8%、ジェネレーター 91.4%。
個別のコア/race・notes と、SQLite・PostgreSQL 17・MariaDB 11.4・MySQL 8.4 の
SQL session 統合テストも成功。サーバー DB は専用の使い捨てコンテナで検証・終了後に削除した。
別アカウント・匿名 session の保持、case / accent / Unicode 表現の byte 一致、
並行失効の件数、属性・flash の削除、古い資格情報・キャンセル・callback/応答障害時の Cookie 拒否を検証した。
notes は CSRF・直近の本人確認・quota・本文なしを要求し、独立プロセスの本人の2 session 失効と
reader の保持、再起動後の拒否、資格情報を変更しない新規 login を確認した。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に notes の共有 SQL session・flash・属性と安定した再確認署名鍵を接続し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.8%、ジェネレーター 91.4%。
最終版 notes と SQL session adapter 単体の SQLite 統合テストも成功。
別インスタンスの login / CSRF、完全再起動後の Cookie・再確認 grant・flash と絶対期限、
grant 転用拒否、logout / password 変更による他 session の失効、鍵不備・保存障害での停止を検証した。
独立した8プロセスが同じ Cookie で認証し、flash は1プロセスだけが取得した。
後続プロセスの再確認 grant 検証・logout・古い Cookie の拒否も成功。
SQL 行の期限切れ削除・保持・総件数上限と鍵・mode の切り替えはアプリ所有とする。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に notes の共有認証制限を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.8%、ジェネレーター 91.4%。
個別のコア/race と最終版 notes の検証も成功。起動時 configure の枠を消費しない設定照合、
別インスタンスと再起動後の login・登録・重要操作・bootstrap 制限、鍵不備での起動拒否、
保存先障害時の認証停止を検証した。8プロセスの実 login は3件だけが認証処理に進み、
残り5件と後続プロセスは429。session と再確認 grant の共有は別設定とする。
ローカル検証であり、外部 CI・frontend build・外部配送は実行していない。

2026-11-03 に標準 HTML 通知 channel と既存 queue / SQLite Outbox の接続を追加し、
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` が終了コード 0 で完了した。
Go 1.26.10 で実装部分 98.1%、生成 Go 全体 94.8%、ジェネレーター 91.4%。
個別のコア/race テストも成功。送信前の入力・context 検証、32件の並行通知の分離、
rollback・送信失敗・DB 再起動後の同じ ID による再試行と成功後の ack を検証した。
queue / Outbox の実行例は worker 設定のテンプレートから HTML と text を描画する。
通知 v1 payload は変更せず、外部通知や frontend build は実行していない。

2026-10-21 に統一 scope 登録 API と生成テンプレートを接続した。
標準テスト一式、race detector、branch-flow self-test、DB 接続なしの GORM モデル・Repository 生成検証に成功。
最終コードのコアテストも race detector 付きで再実行し、statement coverage は 98.0%。
生成器の coverage は 91.0%。自動 constructor 検出と class Entity のマッピングは含まない。

2026-10-18 に `make job` と worker / scheduler CLI、生成 entrypoint を追加し、
Kinmokusei v0.4.3・Go 1.25 で `KRANBELK_RACE=1 sh scripts/test.sh` と
`sh scripts/branch_flow.sh self-test` が終了コード 0 となった。
ジョブの登録・単発実行、期限済みタスクだけの実行、ビルド・handler・task の失敗伝播、
終了シグナル転送、処理中のキャンセル、猶予超過・二度目のシグナルによる強制終了と一時ファイル回収を確認した。
終了時にキャンセル以外の障害が加わった場合も失敗として保持する。
本体の statement coverage は 98.0%、ジェネレーターは 91.0%。
シグナル転送のプロセステストは Linux で実行し、Windows は対象外。

2026-10-12 に cache / storage / event の独立した fake と SQL の型付き test factory を追加し、標準テスト一式と race detector を再実行して終了コード 0 を確認した。生成 Go の statement coverage は 98.0%。

2026-10-11 にローカル file storage と検証済みuploadの連携を追加し、標準テスト一式と race detector を再実行して終了コード 0 を確認した。生成 Go の statement coverage は 98.0%。実 `km-validate v0.2.0` の外部パッケージ統合も成功。同日、それ以前の複合主キーの中間テーブル、新規・既存テーブルの複合インデックス、MySQL 8.4 の日時既定値の修正も検証した。migration の適用・rollback は PostgreSQL 17、MariaDB 11.4、MySQL 8.4 の各実 DB で二巡ずつ成功した。

2026-10-01 に `KRANBELK_RACE=1 KRANBELK_FRONTEND=1 KRANBELK_SQLITE=1 sh scripts/test.sh` 相当の
標準テスト一式を実行し、終了コード 0 を確認した。2026-10-02 には接続プール設定の追加後に
`KRANBELK_RACE=1 KRANBELK_SQLITE=1 sh scripts/test.sh` と MySQL 8.4 実 DB テストを成功させた。
2026-10-03 には基本 CRUD 文生成と順序付きページングを追加後に同じ全体テストと PostgreSQL 14・MariaDB 11.4・MySQL 8.4 実 DB テストを成功させた。
HTTP ポリシー・認証・認可・rate limit・CSRF・session と SQL 接続・起動フェーズの変更を含む本体・生成 provider、API / React の生成・ビルドを確認した。

| 確認項目 | 今回の結果 |
| --- | --- |
| 本体・CLI・hello / constructor 注入 / HTTP ポリシー / 認証 / rate limit / CSRF / session / 名前付きルート / HTML View / 画面付きフォーム例と SQL API の Kinmokusei 型チェック・ビルド | 成功 |
| 生成 Go による本体 HTTP・認証・認可・rate limit・CSRF・session・SQL・名前付きルート・HTML View・CORS・プロキシ・ヘッダー・DI・kernel・エラー・期限・サーバーのテスト | 成功、最新の statement coverage 98.2%（要求値 98.0% 以上） |
| コンポーネント・プロジェクト生成のテスト | 成功、statement coverage 91.4%（要求値 85.0% 以上） |
| race detector | 本体、ジェネレーター、生成アプリのプロセステストで成功 |
| 外部パッケージからの利用 | 型チェック、ビルド、実行に成功 |
| CLI の一連の操作 | 生成、上書き拒否・強制上書き、ルート表示、スモーク、ビルドに成功 |
| worker / scheduler CLI | 生成ジョブの登録、`--once`、失敗伝播、待機中・処理中の停止、強制終了、一時実行ファイル回収と race detector に成功 |
| CLI の失敗検出 | 壊れた health 応答、不正な生成名、模擬 Vasest runner の失敗を想定どおり検出 |
| 生成アプリのプロセス終了 | idle / active request と SIGINT / SIGTERM、起動失敗のテストに成功 |
| API / HTML / React プリセット | ファイル生成を確認。HTML のエスケープ・CSP・JSON health・テンプレート破損時の起動拒否を生成アプリ/実 HTTP で検証。React 設定 JSON のテストに成功 |
| 拡張した生成アプリ | 追加ルート・既存の `/missing` を許容。home / health 欠落・誤った health メソッドを想定どおり検出 |
| React の API 接続とビルド | 生成された `/api/hello` 応答、パッケージ解決、TypeScript / Vite の本番ビルドに成功 |
| 型付き設定・実 env 連携 | 既定値、ファイル・プロセス・明示上書きの優先順位、空値・不正値・I/O失敗・起動前の拒否に成功 |
| request ID・アクセスログ | スコープ・外部IDの検証、32並行リクエスト、最終ステータス・キャンセル分類、実 kinmokusei-log の JSON adapter に成功 |
| readiness | アプリ・グループと成功・失敗・エラーハンドラーの行列、Context 伝播、ログとの対応に成功 |
| DI・request scope | 型・依存・循環の拒否、並行構築、失敗キャッシュ、Context と scope 分離、終了後の拒否に成功 |
| 認証・認可 | アプリ・グループの 401 / 403 / 障害、型・二重認証の拒否、送信済み応答、preflight、64 並行 request scope、bearer / cookie 例・生成 provider の検証に成功 |
| rate limit | アプリ・ネストグループ・IP / account 分離、期限境界・容量・競合・close、128 並行リクエスト、キャンセル・504・障害、CORS とログを検証。SQLite は別接続の DELETE/WAL 競合、再起動、設定不一致・保存障害の拒否、16プロセスでの予算共有と HTTP429 を検証。notes は別インスタンス・再起動後の HTML/JSON login・登録・重要操作・bootstrap の共有、鍵不備・保存先障害での停止、8プロセスの実 login 枠を検証 |
| CSRF | メソッド・ヘッダー・スコープの行列、URL-encoded / multipart フォーム token の検証・本文/part 上限・重複拒否、一時ファイル非作成・本文復元と upload 連携、403 / 障害 / 504、ヘッダー方式で本文の保持、64 並行 session、別 session・期待 token の置換・Authorization で迂回しないこと、cookie / DI 例と生成アプリを検証 |
| session | idle / absolute 境界・容量・期限回収・close、64 並行更新・上限付き並行作成、flash の上限・一度限りの並行取得・更新時引き継ぎ・失効、キャンセル・不正 adapter・障害、Cookie policy と削除、旧 ID / token の失効、遅延取得で旧 Cookie を戻さないこと、匿名ログインから logout までの例・生成アプリを検証 |
| SQL 接続・transaction | 起動 Context での ping、失敗時 close、typed DI、HTTP Context の伝播、接続上限と設定検証、commit / rollback / キャンセル / panic / DB 障害、HTTP 成功応答を commit 後に確定することを模擬 driver で検証。成功時も rollback する helper とキャンセル直後の境界ケースを検証。任意 GORM adapter は別モジュールで検証 |
| SQLite notes CRUD・migration | 任意の追加テストで認証付き JSON / HTML CRUD、ログイン・logout・session 更新・401 / 403・別 session の CSRF 拒否、フォームの入力復元・HTML エスケープ・一度限りの通知、版競合、rollback・キャンセル・DB 障害、再起動後の保存を検証。migration の初回・再起動、旧 DB、履歴の不一致、失敗時の schema 全 rollback を確認 |
| 名前付きルート・URL 生成 | アプリ / グループ / ネストグループ、GET / POST / 任意メソッド、Result handler、redirect、Unicode・予約文字のエスケープ、重複・不正入力の拒否、64 並行生成と Kinmokusei 実行例を確認 |
| HTML View | 共有レイアウト・部品とページ、単独ページ、文字列・URL のエスケープ、登録・描画エラー時の未送信応答、32 並行描画、Kinmokusei 実行例を確認 |
| 画面付きフォーム例 | 名前付き action / redirect、匿名 session・hidden CSRF、型付き入力 DTO・検証、値とエラーの一度限りの復元、HTML エスケープ、成功通知、別 session からの分離を HTTP 自己テストで確認 |
| file storage | バイナリの保存・取得・置換・削除・公開URL、失敗時の一時ファイル回収、危険なパスと外部へのsymlink拒否、容量上限、キャンセル、I/O障害と終了後操作を検証 |
| 検証済みuploadとstorage | フォーム・ファイルの検証後だけ保存、未添付422、ファイル超過413、リクエスト全体の上限413、backend障害500、16並行リクエスト間の分離を検証。実 `km-validate v0.2.0` との外部パッケージ統合も成功 |
| SQL commit 後の通知ジョブ | 型付き通知ジョブを保存 transaction で予約し、commit 後に queue へ投入、独立した worker Context から mail・audit fake に配送する SQLite 例を検証。rollback 時は未投入で、送信履歴も増えない |
| kernel・資源終了 | 全 register → prepare → singleton warmup → boot、逆順終了、途中失敗・キャンセル・期限超過・共通猶予のテストに成功 |
| 生成 provider と注入例 | API / React の生成 factory を実行・ビルド。名前空間別のキー、singleton / controller scope、constructor 注入例を確認 |
| CORS | アプリ / グループ、origin / credentials 行列、成功 / 拒否 preflight、Vary、スナップショット、並行実行と終了済み応答の維持に成功 |
| 信頼プロキシ | IPv4 / IPv6 / mapped IP / CIDR、チェーン、無効設定の維持、Unix・platform 経由の偽装防止に成功 |
| セキュリティヘッダー | 適用スコープ、既定値 / 上書き、不正値・制御文字の拒否、エラー・preflight・生成 provider に成功 |


実ライブラリ統合として、Vasest の HTTP 50 ケースと `km-validate` の 12 ケースを実行し成功した。
加えて `km-validate v0.2.0` の条件付き・配列・ファイル・検索ルールを HTTP 応答と統合して確認した。
意図的に失敗する実 Vasest のケースがコマンド失敗として伝播することも確認した。
React / SQLite の report 実用例は、明示 opt-in の実 Chrome E2E と desktop/mobile の表示確認を追加した。

CI 定義には Linux / macOS / Windows の Go 1.25 と Linux の stable、および Linux の
race detector がある。今回のローカル成功を、各 CI 環境での成功とは扱わない。
React ビルドと `km-validate v0.2.0` HTTP 統合の自動 CI、および Vasest の取得先・commit を指定する手動統合 workflow も追加した。
Vasest の既定の公開取得先は未確認のため、Vasest 統合は自動 push / PR の必須チェックには含めていない。
ケースの詳細は [tests/TEST_MATRIX.md](tests/TEST_MATRIX.md) を参照。

## 未実装の主要領域

| 領域 | 現状 |
| --- | --- |
| アプリケーション設定 | 実行設定の型付け・合成・検証は実装済み。provider の kernel 管理は実装済み。任意の業務設定の標準 DTO は未実装 |
| ログ・可観測性 | request ID・アクセスログ・構造化ログ adapter・readiness・開発用 request profiler の有界 metadata snapshot とオフライン HTML レポートは実装済み。認証付き loopback HTTP inspector と任意の自動更新は実装済み。SQL/CPU 計測・メトリクス・トレースは未実装 |
| DI の追加機能 | 明示登録・scope・起動終了 hook は実装済み。自動 constructor 検出、タグ付きサービス、decorator 等は未実装 |
| 認証・認可・セッション | 型付き主体・名前付きポリシー・DI 伝播と Cookie session adapter・メモリ store・任意の SQL 永続 store・更新・失効・CSRF 連携は実装済み。SQL session は SQLite・PostgreSQL・MariaDB・MySQL で検証。SQLite notes 例には SQL アカウントと役割別 CRUD を追加。共通の登録・パスワード変更・role 変更は実装済み。SessionRevoker による本人の全端末 logout を実装。統一アカウント保存先は未実装 |
| HTTP ポリシーの残作業 | CORS・信頼プロキシ・セキュリティヘッダーは実装済み。rate limit は明示 adapter・メモリ保存先と共有 SQLite 保存先を実装済み。ヘッダー方式と URL-encoded フォーム方式の CSRF、session adapter も実装済み。opt-in HSTS を実装済み。multipart token は件数・本文上限付きで実装済み。構造化 CSP・nonce・report-only を実装済み。Origin / Referer / Fetch Metadata の追加防御と、router / redirect 前の宛先 Host 制限も opt-in で実装済み |
| 永続化 | `database/sql` 接続・typed DI・明示 transaction、rollback 専用 helper と型付き SQL test factory、SQLite と server SQL の一時 DB 初期化、SQLite CRUD と例内の version 付き migration、PostgreSQL / MariaDB / MySQL の SQL・環境別 seed 実 DB 検証、任意導入の GORM adapter とタグ付き model・CRUD repository・同一名前空間の関連生成、SQL migration CLI、SQL seed API と CLI を実装済み。DB 選択時の標準 SQL/GORM 配線を実装。class Entity のスカラーマッピング・基本 CRUD を生成。注入された Entity Repository は SQL / GORM の実行スコープに自動参加する |
| 開発体験 | 生成スモークは追加ルートに対応済み。backend watch、asset build / 配信、新規 React の opt-in 配線、frontend 開発サーバー同時起動、認証付きテスト helper、request profiler の metadata 収集と HTML レポートを実装。生成 SQLite API・HTML・React の認証から保存・通知までを共通サービスで接続。React の本番 build・クライアント/HTTP・実 Chrome E2E と desktop/mobile 表示も検証。認証付き loopback HTTP inspector と任意の自動更新は実装済み。認証付き開発用エラーページも実装済み。CLI 全体の一貫化と中規模の実用例は残作業 |
| 高度な通信・ジョブ | メモリ queue・worker・固定間隔 scheduler、起動 CLI と SQL commit 後の通知ジョブを実装済み。永続 queue、SSE / WebSocket は未実装 |
| ビュー・フォーム・国際化 | 名前付きルート、HTML テンプレート、レイアウト・部品、flash adapter と型付きフィードバック helper、画面付きフォーム例、SQL アカウントとポリシーによる SQLite CRUD 画面、任意のメッセージカタログと英日フォーム翻訳を実装済み。統一アカウント保存先、包括的な CLDR 書式化は未実装 |
| 状態・ファイル | session の認証・期限・更新・失効、任意の SQL 永続 store と追加 migration による永続 flash・任意属性、TTL 付きメモリ / SQLite 共有 cache と交換可能な cache adapter、ローカル file storage と検証済みuploadからの保存、cache / storage の独立したテスト用 fake を実装。streaming と remote storage adapter は未実装。cookie と静的ファイル配信は実装済み |
| イベント・通知 | 型付き同期イベント dispatcher / listener、SQL commit 後配信、通知 channel・text テンプレート・SMTP・text 代替付き HTML mail・通知ジョブと fake を実装。永続 staging は任意の SQLiteOutbox を提供。HTML mail テンプレートの文脈別エスケープと上限、既存通知 job を描画する標準 HTML channel を提供。上限付きの明示 byte 列添付と mixed MIME を提供。inline image と外部 broker の配送は未実装 |
| フルスタックの開発支援 | DB の rollback 専用 helper・型付きデータ生成・SQLite / server SQL 一時 DB 初期化、名前付きルート・URL 生成、認証付き TestClient、queue / mail / notification の条件付き件数検証と fake clock 実用例、request profiler の metadata snapshot と HTML レポートは実装済み。生成 SQLite API・HTML・React の共通サービスによる認証・入力・保存・通知を統合し、React の実ブラウザー操作も検証。認証付き loopback HTTP inspector と任意の自動更新は実装済み。認証付き開発用エラーページも実装済み。中規模の実用例は未実装 |

M0〜M4 の完了条件を実装・ローカル検証済み。HTTP・DI・運用設定・認証の接続口と Cookie session / CSRF を組み合わせられる。任意の SQL 永続 session store は SQLite・PostgreSQL・MariaDB・MySQL で検証済み。M5 の SQL 接続・transaction 境界、rollback 専用 helper と型付き test factory、SQLite / server SQL 一時 DB 初期化、SQLite CRUD と migration の例、任意 GORM adapter と model・CRUD repository・同一名前空間の関連生成、SQL migration CLI、環境選択付き SQL seed API と CLI、配布前の migration SQL 照合を実装。環境別 seed は PostgreSQL・MariaDB・MySQL の実 DB でも再実行・rollback を検証済み。M6 は名前付きルート、HTML View、レイアウト・部品、交換可能な flash adapter、型付きフォームフィードバック、URL-encoded フォーム CSRF、入力復元・エラー表示、SQL アカウントと役割別の SQLite HTML / JSON CRUD、任意の locale・メッセージカタログまで進行。DB 選択時の標準 SQL/GORM 配線を実装。class Entity のスカラーマッピング・基本 CRUD を生成。Entity Repository の自動参加は実装。共通の登録・パスワード変更・role 変更の基盤を実装。共通再設定 broker は実装済み。notes の任意 redeem API は接続済み。HTML redeem も接続済み。任意の SQLAccountStore で4 DBの共通アカウント保存先を提供。確認済み宛先の任意 migration と所有確認/削除・配送 resolver を提供。運用者設定の SQL TOTP と、秘密を外部に保持した準備・復元・所有証明付き有効化/交換/解除を提供。任意の変更監査を同じ transaction で保存できる。イベント通知の Outbox を提供。自己管理画面と本人向け宛先 snapshot の標準統合は未実装。段階数の半分が完了したが、段階ごとの規模が異なるため、フルスタック全体の完成率 50% を意味しない。
M7 の同期イベント配信は、登録順、型不一致、失敗停止、キャンセル、並行実行、SQL commit 後配信を検証済み。ローカル file storage は安全なキー、パス閉じ込め、容量上限、失敗時の一時ファイル回収を検証済み。cache / storage / event の fake はインスタンス間の分離と失敗注入を検証済み。
未実装項目の優先順位と残作業は ROADMAP で管理する。
