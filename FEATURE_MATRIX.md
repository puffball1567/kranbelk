# Laravel・Symfony を参照した機能比較と実装計画

更新日: 2026-11-28。Kranbelk 0.1.0 のソース・テスト・[機能一覧](FEATURES.md)に基づく。
目標は Symfony の構成力と Laravel に近い直感的な開発体験。比較対象の名称は
[Laravel 13.x](https://laravel.com/framework/docs/13.x)と
[Symfony](https://symfony.com/doc)の公式ドキュメントから採った。
両フレームワークでも一部の機能は追加パッケージを使う。この表は同等の API や完成度を保証しない。

**判定:** ✅ 基本機能を実装、◐ 一部または任意 adapter のみ、❌ Kranbelk の統合機能として未実装。
外部の Go ライブラリをアプリから呼べるだけでは、Kranbelk の実装に数えない。
**優先度:** P0 は現在の M5〜M7 を閉じるための作業、P1 は M8 と重要な M6/M9 の不足、P2 は後続候補。
着手順の詳細と完了条件は [ROADMAP.md](ROADMAP.md) が正本。

CLI は Kinmokusei v0.4.10 / v0.4.12 で型チェック・ビルドに対応。
本体も両版の型チェックを通過。登録・password 設定・予備コード verifier・DI・ログ解除の
不正設定入力に対する v0.4.12 の回帰検証を追加した。全523件のコア機能テスト、notes・SQLite保存先の統合検証とEntity CRUD・関連取得・楽観ロックは v0.4.12 で通過した。
v0.4.12の生成panic分岐を区別する測定判定と全523件/raceが通過した（実装98.2%、raw89.1%、しきい値98%）。公開kinmokusei-log v0.2.1・Vasest v0.1.1で標準テスト全体、SQLite/React/raceと実HTTP 50件・入力検証12件を通過した。CI指定はv0.4.12、フレームワーク最低版はv0.4.10とし、実Vasestも通常CIに追加した。未公開ライブラリの修正差し替えは使用していない。
password 変更・再設定・復旧先確認の lookup 不在と必須 callback 検証も移行した。
権限変更・TOTP と資格情報付きセッション/再認証の構成検証・属性取得結果も移行した。
セッション保存先の空結果・構成不備と全セッション失効の拒否処理も移行した。
`current(null)`（Go `nil`）の Result エラー化を解決し、標準 adapter で認証 middleware に接続した。
キャッシュ・レート制限の不正な戻り値と構成不備の検証も移行し、未ヒット/許可との区別を維持した。
ジョブ投入/取得・失敗記録と worker/scheduler/fake matcher の欠落検証も移行した。
メール/通知の入力・標準 adapter callback・添付/宛先一覧の null 要素と私的 mailer 構成の拒否も移行し、配送・発行前の検証を維持した。
Outbox の lease/配送 callback/DB/clock の欠落も移行し、拒否時の所有状態・試行回数を維持した。lease の入力/取得ジョブを独立コピーし、所有確認用 receipt のジョブ不在も明示した。
SQL transaction/rollback/commit 後イベントの callback・DB・配送先と SQL 登録の Kernel 欠落も移行し、不正設定での BeginTx・予約消費を防ぐ。設定修正後の commit-only 配送と scope の単一使用を維持した。
seeder/factory/一時 SQLite テスト DB の設定欠落も移行し、バッチ全体の事前検証と factory の型契約・rollback 専用処理を維持した。
冪等処理の callback 欠落も移行し、callback の単一実行と終了後の拒否、未完了 adapter の結果拒否を追加した。型付き再送結果・transaction と commit 後失敗の区別を維持した。
HTTP 認証/認可と名前付き policy の欠落検証も移行し、登録前の拒否・ability 名の未消費・修正後の401/403/200経路と型付き principal を維持した。
イベント listener・監査 append/clock の欠落も移行し、イベント名/型の未消費と監査の時計/保存前の拒否を維持した。
SQL accountのlookup/lease/監査設定/MFA結果も移行し、全SQLiteのrace・別プロセス/再起動と、公開依存による生成account notice/Outbox CLIをv0.4.12で確認した。
migration up/down とサーバー DB fixture の管理用 DB/接続情報 callback 欠落も移行し、出力・パス確認/接続/DDL 前の拒否と既存ファイル/借用 pool の維持を検証した。

## HTTP・アプリケーション基盤

| 領域 | Laravel の例 | Symfony の例 | Kranbelk の現状 | 判定 | 次の作業 |
| --- | --- | --- | --- | --- | --- |
| ルーティング | Routes | Routing | HTTP メソッド・グループ・明示登録 | ✅ | — |
| 名前付きルート・URL 生成 | Named routes | Named routes | 通常パス変数・終端 catch-all・明示 query 配列、名前付き route metadata・現在のルート名・アクセスログと CLI 表示に対応。catch-all の階層 escape、曖昧値/生成サイズの拒否、繰り返し query と queryAll の分離を検証 | ✅ | — |
| ミドルウェア | Middleware | Kernel / listeners | アプリ・グループの前後処理と中断 | ✅ | — |
| リクエスト・レスポンス | Request / Response | HttpFoundation | パラメータ取得、JSON・text・redirect 等 | ✅ | — |
| エラー処理 | Exception handling | Error handling | Result 伝播、404 / 405 / 500 カスタマイズ | ✅ | — |
| DI・起動終了 | Container / Providers | Service container / Kernel | 型付き DI、統一 scope 登録（DEFAULT / REQUEST / TRANSIENT / INSTANCE）、provider。生成 Controller / Service / Repository も統一 API を利用 | ✅ | — |
| 高度な DI | 自動解決等 | Autowiring / tags / decorators | 明示 factory のみ | ◐ | P2: 必要性を検討 |
| 設定・環境変数 | Configuration | Config / Env | 実行設定と生成アプリの env 連携 | ◐ | P1: 業務設定の共通規約 |
| CLI・生成 | Artisan | Console / Maker | API / HTML / React の new、make / routes / test / build / assets:build / serve | ✅ | — |
| watch・自動再起動 | 開発環境の統合 | 開発ツール | backend の `serve --watch`、内容 hash による変更検出・保存の集約・直列 build・再起動、build 失敗後の編集待ち、終了猶予を実装。`--frontend` の併用中も frontend を維持する | ✅ | — |
| フロントエンド統合 | Frontend / Vite | AssetMapper 等 | React プリセット、順序付き build、FrontendBundle 配信。opt-in 配線と `serve --frontend` の開発サーバー管理。SQLite report の共通サービス・cookie JSON/CSRF・文字列 ID・receipt を本番 build と実 Chrome で検証 | ◐ | P1: M9 の CLI 全体の一貫化・中規模の実用例 |

## 入力・画面・セキュリティ

| 領域 | Laravel の例 | Symfony の例 | Kranbelk の現状 | 判定 | 次の作業 |
| --- | --- | --- | --- | --- | --- |
| DTO バインド | Request | Request mapping | JSON / query / URI / form | ✅ | — |
| Request 検証 | Validation / Form Request | Validator / request mapping | 処理前の bind → rule → handler、400 / 422。`make request --fields` で JSON / form / query / URI の scalar class と入力元別 adapter を生成 | ✅ | — |
| 検証の自動配線 | Form Request | Attributes / constraints | ルールと認可を明示接続。ORM 検索も明示 | ◐ | P1: 再利用規約を整備 |
| HTML テンプレート | Blade | Twig | `html/template` の layout・部品・ページ、HTML プリセットの型付き data・Result controller と起動時 template 検証 | ✅ | — |
| フォーム部品 | 入力復元等 | Form component | CSRF・flash・入力復元・エラー表示の helper と例 | ◐ | P1: M6 の共通手順 |
| 認証 | Authentication | SecurityBundle | bearer / cookie adapter と型付き主体。共通 PasswordHasher / PasswordChanger、任意 PBKDF2 adapter、再ハッシュ判定・比較更新・認証バージョン付きセッションを提供。SQLite notes は SQL アカウントと旧ハッシュの競合付き更新を検証。共通 AccountRegistrar と opt-in の notes 登録 API を追加。共通 AccountRoleChanger と管理者専用の notes role 変更 API、IP/subject の AuthenticationLimiter と notes への接続を追加。RecentAuthentication と重要操作の再認証、TOTPVerifier と notes の任意 MFA、単一使用のリカバリーコードと原子的な再発行、PasswordPolicy の blocklist 照合と共有 hasher の並行数制限、任意の SQLite login/再確認監査、登録・password/role・recovery-code 更新と監査の原子的保存を追加。PasswordResetBroker の共通基盤と SQLite 参照テストを追加。notes の SQLite 保存先と opt-in redeem API を接続。匿名要求の空202・非同期 account 検索と共有予算も提供 | ◐ | P1: 因子自己管理画面・本人向け通知 |
| 認可 | Gates / Policies | Voters / access control | callback 判定と 403、型付き `PolicySet<T>`。notes 例は保存済み役割で HTML / JSON の書き込みを制限 | ◐ | P1: resource 単位の権限管理 |
| 永続アカウント保存先 | User model / authentication storage | User provider / persistence | 任意 SQLAccountStore が SQLite/PostgreSQL/MySQL/MariaDB の登録・password/role CAS・reset 保存/単一消費を既存サービスに接続。byte 単位の主体比較、資格情報の世代更新と proof の同時無効化、CredentialSessions の version 読み取りを提供。任意 migration で所有確認/削除と確認済み宛先 resolver を追加。運用者設定の TOTP 因子/カウンターを外部秘密 resolver と接続。fresh TOTP による予備コード一式の発行/置換と単一消費、期限付き準備・復元・新旧因子の所有証明付き有効化/交換/解除も提供。任意の `withAudit` で変更とキー付き参照の監査行を同時保存。`withNotifications` でイベントの配送予約と4 DBの lease/retry、失敗一覧・世代照合付き再投入/削除、明示 lease 延長・継続 poll と任意生成の通知 CLI を提供 | ◐ | P1: 因子自己管理画面・本人向け通知とアプリ transaction の統合 |
| セッション | Session | Session | メモリ・任意 SQL store、期限・更新・失効。追加 migration で SQL flash と任意属性を共有保存。notes は任意の SQL session / 安定した再確認署名鍵を設定で接続。SQL の件数上限付き期限切れ削除と notes の保守コマンドを提供 | ◐ | 資格情報の更新時は bound session を拒否。本人の全端末 logout をメモリ/SQLで提供。session 一覧・端末別管理・SQL 総行数上限は未実装。保守のスケジュールはアプリ所有 |
| CSRF・HTTP 保護 | CSRF / security | CSRF / security | ヘッダー・URL-encoded / multipart form、CORS、各種ヘッダー。multipart は本文/part 上限と一時ファイルなしの検証。opt-in HSTS は直接 TLS / 明示した終端プロキシに限定し、IP 転送と別に信頼設定。構造化 CSP / request nonce / report-only と ViewSet の no-store、unsafe method の Origin / Referer / Fetch Metadata ガード、router / redirect より前の宛先 Host allowlist を追加 | ✅ | 継続: アプリ固有の origin / policy 設定 |
| Rate limiting | Rate limiting | RateLimiter | 固定窓メモリ store、共有 SQLite store、差し替え口。SQLite は HMAC 参照、起動時の設定照合、別接続・複数プロセス・再起動後の予算を維持。notes は任意の共有制限を設定で選択し、鍵不備で起動を拒否。任意 SQLRateLimitStore が SQLite/PostgreSQL/MySQL/MariaDB でも同じ契約を提供し、各 DB で16プロセス競合を検証。任意Redis storeはTLS標準・HMAC参照・明示設定・noeviction・server TIMEと原子的な予算/容量判定を提供 | ◐ | P1: fleet全体のpassword-work budget、Redis Cluster/Sentinel |
| 翻訳・locale | Localization | Translation | 任意のメッセージカタログ、`Accept-Language` 選択、基本複数形、フォーム例の検証・通知を英日で切替 | ◐ | P2: CLDR の全複数形・日付/数値書式 |
| パスワード再設定・メール確認 | 専用機能・starter kit | Security 関連構成 | PasswordResetBroker が期限付き256-bit token・digest・credential version・policy/hash と atomic store を調停。SQLite の rollback・再起動・別接続の単一消費を参照 adapter で検証。notes は既定無効の session/CSRF・quota 付き redeem API と digest/password/audit の同時保存を提供。任意 HTML の確認入力・body 限定 form・秘密値非再表示と PRG も提供。私的な PasswordResetMailer と宛先 resolver/fake 検証も追加。宛先 version 固定と notes の永続保存・変更/削除時失効を追加。任意 SMTP 設定と私的 service の起動時検証/終了時取消を提供。本人の password/MFA と writer CAS を要求する削除 API・宛先変更時監査を追加。新規宛先の確認待ち・現在の password/MFA による私的な所有確認を追加。認証付き JSON API と共有配送予算を追加。認証付き HTML と一覧 link、秘密値非表示・固定 PRG も追加。期限切れ proof の有界な保守 CLI と、旧宛先通知の原子的 Outbox 保存・再試行ワーカーも提供。匿名 JSON 要求の非同期受付・共有制限・確認済み宛先への dispatcher を追加。同じ受付/予算による匿名要求 HTML、入力非表示・固定 PRG と Chrome desktop/mobile も追加。任意の完了通知で password/proof/監査と確認済み宛先 job を同時保存し、独立 dispatcher で再試行。任意 SQLAccountStore で登録・password/role 更新・reset 保存/消費を4 DBへ提供。任意の追加 migration で確認宛先の所有確認・削除・配送 resolver を提供。変更監査は任意で統合。イベント通知 Outbox を任意で統合。本人向け宛先は別途必要 | ◐ | P1: 標準保存先への公開要求受付・通知統合 |

## データ・状態・非同期処理

| 領域 | Laravel の例 | Symfony の例 | Kranbelk の現状 | 判定 | 次の作業 |
| --- | --- | --- | --- | --- | --- |
| SQL 接続・transaction | Database | Doctrine DBAL 等 | `database/sql` と provider、native transaction 境界を実装。高レベル API は自動管理を標準・手動管理を選択可能とする方針を確定。生成 Entity Repository の自動参加・手動管理・commit 後配信を実装 | ✅ | 継続: 入れ子の savepoint 等 |
| DB 方言・実 DB 検証 | SQLite / MySQL / PostgreSQL | Doctrine drivers | SQLite / PostgreSQL / MariaDB / MySQL を検証 | ✅ | — |
| Query builder | Query Builder | Doctrine QueryBuilder | 生成Entityの `query()` にwhere／比較／IN／NULL・OR／条件グループ・has／whereHas等の関連先存在条件・belongs-toのjoin／leftJoinと関連列条件／順序・orderBy・first／count／countDistinct／countNotNull／符号付き整数sum・min・max・数値のavg・文字列／整数キー別sumBy／minBy／maxBy／avgByと集計値によるorderByAggregate／親／明示JOIN先の列を取得する型付きDTO／文字列countBy・整数countByInt／countByUint・havingCount／orHavingCount／orderByCount／exists／get／page・ルート／明示JOIN先の文字列・整数・日時の複数列によるcursorPageを提供。withによる関連class復元と実行時transaction参加を維持する。列許可リスト・値のbind・型／容量制限を提供。DB別の検証範囲は[テスト一覧](tests/TEST_MATRIX.md)を参照。database.table() で任意テーブルのINNER／LEFT JOINと型付き投影にも対応 | ◐ | P1: 小数の厳密集計 |
| ORM・関連 | Eloquent | Doctrine ORM | PostgreSQL / MariaDB / MySQL / SQLite の任意 GORM adapter、モデル・repository・関連生成。DB 選択時の標準 SQL/GORM 配線、class Entity の Context 引数不要の CRUD、共通の `query().where()` / `with()` / `orderBy()`、nullable・opt-in 楽観ロックと明示的な複数段の型付き関連読み込みを生成 | ◐ | 同じ名前空間の belongs-to / has-many / many-to-many 読み込み（最大8段・64パス）、多対多の追加・解除・一括置換に対応 |
| Migration | Migrations | Doctrine Migrations | `.km` blueprint・SQL・適用・rollback、配布前照合とコンパイル済み SQL の読み取り専用実行。SQLite は新規テーブル SQL pair の生成・適用に対応。外部 migrate binary が必要 | ✅ | P2: online 変更の実用例 |
| Seed・factory | Seeders / Factories | Fixtures 等 | 環境タグ付き SQL seed・CLI、型付き `SQLFactory<T>` と rollback 専用テスト helper。SQLite と PostgreSQL / MariaDB / MySQL の一時 DB 作成・migration 適用・seed 実行を検証 | ◐ | P2: fixture の組み立て API |
| Cache | Cache | Cache | メモリ、SQLite/4 DB SQL、任意Redisの共通CacheStore。SQLの共有容量・binary identity・TTL・rollbackと4 DB/race/16プロセスを検証。RedisはTLS標準、証明書/認証/ACL、境界/破損/expiry/deadline、16プロセス共有を検証。Redisのeviction/永続化はサーバー所有 | ◐ | P2: backend拡充・Cluster/Sentinel |
| Event | Events | EventDispatcher | 型付き同期 dispatch と SQL commit 後配信。job の永続 staging は SQLiteOutbox / 任意SQLJobOutbox。同期 listener の自動永続化なし | ◐ | P1: 同期イベントと外部 transport の接続 |
| File storage | File Storage | Filesystem 等 | 交換可能な保存API、ローカル実装とテスト用fake、検証済みuploadの保存。streaming・remote backendは未実装 | ◐ | P2: streaming / remote backend |
| Queue・worker | Queues | Messenger | メモリ FIFO queue、名前付き worker、インライン retry・指数 backoff、メモリ失敗記録、SQL commit 後の投入、通知ジョブ、queue fake、`make job` と `queue:work` を実装。`runJobs` / `queue:work --max-jobs` で成功件数を制限し、再試行・失敗/取消・未取得ジョブの契約を維持する。SQLiteOutbox の lease 配送は専用 entrypoint | ◐ | P1: M8 |
| 大量データ処理 | Queue batches | Messenger workers | 型付き [`runBatch<T>`](QUEUE.md#parallel-batches) による上限付き並行処理・取消・終了待ち。SQLite / PostgreSQL / MySQL / MariaDB のSQL API・生成Repositoryで業務更新とチェックポイントを同時に保存し、同じキーで再開できる。[SQL Outboxへの引き継ぎ](QUEUE.md#continue-a-batch-through-the-sql-outbox)は次のジョブも同時に確定する | ◐ | P1: 性能比較 |
| 永続ジョブ配送 | Database queue / outbox | Messenger transport / outbox | SQLiteJobOutbox で業務更新と同時保存・lease・永続 retry/failed・owner token・件数上限と再起動後配送を実装。専用 `outbox:work` / `outbox:schema` と SQLite project entrypoint を追加。失敗一覧 `outbox:failed` と世代照合付き手動再投入 `outbox:retry` を提供。custom worker の明示 lease 延長と writer lock 後の所有権時刻判定を追加。任意SQLJobOutboxで4 DBの汎用ジョブと共有容量・raw byte payload・lease/renew/retry/failed世代と削除を提供。各DB/race/16プロセスを検証。任意の自動heartbeatと最大実行時間、延長失敗/所有権喪失時の取消を提供。CLIのheartbeat/job-timeout指定にも対応。明示drainで受理済み配送の完了後に停止し、新規取得を抑止。標準/任意SQLのCLIでack成功件数上限・空poll終了も提供。timeout・lease所有確認・強制終了を維持。`make outbox --backend` でCLI用entrypointを生成し、既存操作とv2専用discardを提供 | ◐ | P1: 外部transport |
| 定期実行 | Task Scheduling | Scheduler | 固定間隔タスクの登録・連続起動、重複実行抑止、fake clock による期限検証、`make task` のクラス生成、生成 entrypoint と `schedule:work`、callback を実行しない `schedule:list` / `snapshot()` の metadata 取得。任意CronTaskSchedulerで5項目cron・明示timezone・夏時間/うるう日・次回metadataと重複抑止を提供。`make scheduler`でinterval/cronを生成し標準work/listへ接続。任意RedisLeaseStoreで単一authorityの協調leaseを提供。`make scheduler --lease redis`でinterval/cronの取得後登録・standby待機・once skipとRedis非接続のlistを生成。HA/fencing・永続的な実行重複排除は未実装 | ◐ | P1: M8 |
| Mail・notification | Mail / Notifications | Mailer / Notifier | STARTTLS 必須の SMTP adapter、名前付き channel 選択、text テンプレート、SQL commit 後の通知ジョブ、送信履歴と障害注入が可能な fake を実装。SQLiteOutbox による通知 job 同時保存・再起動後配送を追加。text 代替付き HTML mail の multipart/alternative 送信と fake の履歴保持を追加。上限付き HTMLMailTemplate の文脈別エスケープを追加。標準 HTML 通知 channel を既存 queue / Outbox job と接続し、worker 側の設定で描画。件数・容量・metadata 上限付きの添付と text/HTML mixed MIME、fake を追加。inline image は未実装 | ◐ | P1: M8 |
| リアルタイム配信 | Broadcasting | Mercure 等 | 型付きJSONのSSEと書き込み期限、heartbeat、切断伝播、再接続ID検証。`LiveFeed<T>` で最新の状態を上限付きで共有し、`runBatchWithProgress` から複数のブラウザへ進捗を配信。`SharedLiveFeed<T>` は共有キャッシュ経由でワーカーとWebプロセスを接続 | ◐ | P2: 永続イベント履歴と WebSocket |

## 運用・テスト・API 開発

| 領域 | Laravel の例 | Symfony の例 | Kranbelk の現状 | 判定 | 次の作業 |
| --- | --- | --- | --- | --- | --- |
| ログ・health | Logging / Health | Logger 等 | request ID、access log、liveness / readiness | ✅ | — |
| Metrics・trace・profiler | 関連ツール群 | Web Profiler 等 | 既定無効・development 明示の request profiler に有界 metadata snapshot・オフライン HTML と明示的な認証付き loopback HTTP inspector を提供。既定の手動表示と2〜60秒の明示自動更新、再認証・非表示タブ休止・失敗停止に対応し、診断アクセスは統計から除外。ID・生 URL・本文・例外は保持しない。SQL/CPU 計測・metrics/trace は未実装 | ◐ | P2: SQL/CPU 計測・metrics / trace |
| 開発用エラー表示 | Debug error pages 等 | Error handler 等 | 明示 development・loopback・認証・HTML 優先時に選択済み診断文と静的 route を表示。既定/JSON/拒否/障害/close は汎用500。no-store/CSP・escaping・文字列上限。raw 例外/stack/入力は自動公開しない | ✅ | — |
| HTTP・DB テスト | HTTP / Database testing | WebTestCase 等 | HTTP テスト、smoke、rollback transaction、明示的な test verifier と TestClient ごとの認証。認可・DI・CSRF を統合し実 HTTP 偽装を拒否。生成 SQLite API/HTML/React の入力・Entity 保存・rollback・commit 後イベント/queue・通知・所有者 receipt を検証。API は mail retry・fake clock も統合 | ◐ | P1: 中規模の実用例 |
| Factory・fake・browser E2E | Factories / Fakes / Dusk | Fixtures / BrowserKit 等 | SQL fixture と一時 DB、cache / storage / event / queue / mail / notification fake、条件付き件数・未送信検証。React の実 Chrome E2E は通信再送を含む応答喪失・GET 復旧・配信保留・worker・所有者・logout と desktop/mobile を検証。型付き `runIdempotent<T>` と store/transaction adapter を提供し、共通 receipt を API の任意 header・HTML のキー付きフォーム・React へ接続。SQLite・PostgreSQL・MariaDB・MySQL で2プロセス同時実行・再起動・保存時刻 migration と明示的なバッチ削除を検証。HTML の CSRF/タブ分離と replay/GET 復旧も提供 | ◐ | P1: M9 の実用例の拡充 |
| API 仕様・client 生成 | API Resources 等 | Serializer 等 | 型付き JSON 応答のみ。OpenAPI・client 生成なし | ❌ | P2: DTO / route metadata 設計 |

## 更新規則

- 機能を追加・変更したときはこの表の現状・判定と [FEATURES.md](FEATURES.md) を同時に更新する。
- 完了条件、作業順序、保留理由は [ROADMAP.md](ROADMAP.md) に記録する。
- `✅` は代表的な成功・失敗・境界条件のテストで確認してから付ける。任意 adapter や例だけならその旨を現状に残す。
- ローカルテスト成功と CI 成功は区別し、検証履歴は [tests/TEST_MATRIX.md](tests/TEST_MATRIX.md) に残す。
