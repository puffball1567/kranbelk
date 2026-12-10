# Kranbelk ロードマップ

更新日: 2026-11-28。
Kinmokusei v0.4.12 と公開依存で標準テストを通し、CI指定版を更新した。最低版はv0.4.10を維持する。JSON snapshot・入力 adapter・型契約を保持する DI / 認証 / イベント格納を検証した。入力 API は `RequestInput<T>` を受け取って値を返す方式とする。検証の範囲とカバレッジは [テスト行列](tests/TEST_MATRIX.md) を参照。
実装済みの事実は [FEATURES.md](FEATURES.md)、到達目標は [DESIGN.md](DESIGN.md) を参照。
Laravel・Symfony の代表機能と照らした実装状況・優先度は [FEATURE_MATRIX.md](FEATURE_MATRIX.md) で管理する。
Symfony のような重厚なフルスタック Web フレームワークと、Laravel くらい直感的な使い心地を目指す。
この到達目標はユーザーの指定に基づく。以下の実装順序と API の詳細は提案であり、過去の計画の復元ではない。
実施日・リリース番号は未定。着手前に各段階の API 契約を具体化する。

## 方針

Kranbelk は Kinmokusei のフルスタック Web アプリケーション体験を提供し、Gin を HTTP エンジンとして使う。
HTTP 以外でも再利用できる設定・ログ・検証・永続化などは、独立したライブラリとの連携を優先する。
標準 adapter、service provider、規約と設定済みプリセットで、日常の作業を少ない記述で進められるようにする。
標準構成が選ぶ ORM や認証方式は文書化し、明示的に交換できるようにする。ORM は GORM を採用する方針を確定した。既定 DB や queue backend 等は未定。
既存の明示的なルート登録とネイティブ API を維持する。

新しい機能は、API の成功・失敗・境界条件、スコープ、キャンセル、送信済みレスポンスへの影響を
定義したうえで実装する。ソース、例、生成テンプレート、テスト、文書を揃えて完了とする。

## 段階と進捗

| 段階 | 状態 | 目標 | 先行する作業 |
| --- | --- | --- | --- |
| M0: HTTP と CLI の基盤 | 実装済み | HTTP アプリを生成・テスト・起動・終了できる | — |
| M1: 生成アプリと検証の整備 | 実装済み・ローカル検証済み | 雛形を拡張してもテストを維持でき、React プリセットも実際にビルドできる状態を確認する | M0 |
| M2: 設定と運用情報の統合 | 実装済み・ローカル検証済み | 型付き設定、アクセスログ、request ID を一貫した方法で扱える | M1。設定とログは独立して実装可能 |
| M3: 依存とライフサイクルの管理 | 実装済み・ローカル検証済み | コントローラー・サービスの依存と起動・終了処理を明示的に構成できる | M2 の設定・エラー契約 |
| M4: HTTP ポリシーと認証の連携 | 実装済み・ローカル検証済み | CORS 等のポリシー、認証・認可、session の更新・失効と CSRF を組み合わせられる | M2。状態を持つ認証には M3 |
| M5: 永続化と実用例 | 進行中・SQL 境界、SQLite CRUD、3 DB の SQL 検証、任意 GORM adapter、型付きテスト fixture を実装 | 永続化を選択可能な形で接続し、実用的な CRUD アプリを示す | M3。認証付きの例には M4 |
| M6: ビューとフォーム | 進行中・認証付き SQLite HTML / JSON CRUD、共通の登録・パスワード変更・role 変更を実装 | HTML、入力検証、session、flash を統合した画面付きアプリを作れる | M3 / M4。CRUD の実用例には M5 |
| M7: 状態・ファイル・イベント | 進行中・メモリ / 4 DB / Redis 共有 cache、ローカル storage、同期イベント、SQL commit 後配信、テスト用 fake を実装 | cache、storage、イベントを同じ設定・DI 規約で使える | M3。session 属性・flash は M6 で先行 |
| M8: ジョブと通知 | 進行中・queue、worker retry、fake、SQL commit 後通知ジョブ、固定間隔 scheduler、SMTP、名前付き通知 channel と text テンプレート、worker / scheduler CLI、SQLite Outbox を実装 | queue、定期実行、mail、notification を統合する | M3 / M7 |
| M9: フルスタックの開発体験 | 進行中・backend watch、asset build / 配信、機能テスト用 fake 検証を実装 | 規約、CLI、profiler、テスト helper、プリセットを一貫させる | 各領域と並行し、M6 / M8 後に全体を検証 |

M0 は基盤の実装完了を表す。フルスタックの全機能完成や、すべての運用条件に対する保証を意味しない。
CLI・テスト helper・文書は各段階でも更新し、M9 まで先送りしない。
最初のフルスタック到達点は、M6 までを組み合わせた「認証付きの画面と API を持つ永続化 CRUD」とする。
M8 ではそれにジョブ・通知を接続し、同期処理から非同期処理まで同じ規約で扱う。

## コンパイラー互換性

- [x] CLI の省略可能なプロセス状態・終了待ちのエラー・受信シグナルを明示し、Kinmokusei v0.4.10 / v0.4.12 で型チェック・ビルドを維持する。複数の停止エラーと元の原因を保持する。
- [x] 本体の取得成否・任意フック・再設定チケット/宛先・Outbox lease を明示し、両版の型チェックを通す。汎用型の空値生成を除き、利用例・生成フックを更新し、v0.4.10 の全コア/race・98%基準を維持する。
- [x] 登録・password 設定・予備コード verifier の必須 callback 欠落を実行前に Result エラーで拒否する。DI factory/resolver/container・ログ/エラーハンドラー解除の null 許容性を明示し、v0.4.12 の回帰検証を追加する。
- [x] password 変更・再設定・復旧先確認の保存先 lookup の不在を型で明示する。必須 callback の欠落と policy/clock の未指定を Result エラーで拒否し、既存の期限・再利用・並行更新・失敗時の契約を維持する。SQL adapter と利用例も更新する。
- [x] 権限変更・TOTP の lookup 不在と資格情報付きセッション/再認証の属性取得結果を明示する。構成不備・許容する未指定引数を既存の Result エラーで拒否し、認可前の拒否・単一消費・session/proof binding を維持する。SQL account/session adapter と利用例を更新する。
- [x] session 保存先の create/load/rotate の空結果と構成不備を Result エラーで拒否する。キャンセル優先・Cookie 非発行・rotation 前の旧情報検証と全 session 失効の拒否処理を維持し、標準 adapter と生成アプリで確認する。
- [x] cache/quota 保存先の空結果・必須 callback・decoder・DB/clock の欠落を既存の Result エラーで扱う。未ヒット・空文字 hit・不正な取得結果を区別し、レート制限/認証/メール予算で不正な判定から後続処理を許可しない。標準 adapter と共有キャッシュ/notes を更新する。
- [x] ジョブ投入/取得と失敗記録、worker/scheduler/fake matcher の欠落を型で明示し、既存の Result エラーで拒否する。不正な取得結果で handler/retry/記録を始めず、不正な定期実行登録で clock/名前予約を変更しない。既存の commit 後配送と実行順序・重複抑止を維持する。
- [x] メール/通知の未設定入力・標準 adapter callback・添付/宛先一覧の空要素、template/worker/dispatcher と私的 mailer の構成不備を Result エラーで拒否する。配送・宛先検索・token 発行前に検証し、既存添付・fake 履歴/障害注入・channel 登録状態を維持する。公開入力型・利用例も更新する。
- [x] Outbox の lease・配送 callback・DB/clock 欠落を Result エラーで拒否し、時計/DB アクセス・claim の前に検証する。拒否時の試行回数・所有 token/期限と renewal の永続 ID/token による認可を維持する。lease の入力/取得ジョブを独立コピーし、所有確認用 receipt のジョブ不在を明示する。
- [x] SQL transaction/rollback と commit 後イベントの callback・DB・dispatcher、SQL 登録の Kernel 欠落を Result エラーで拒否する。BeginTx/接続・予約消費の前に検証し、不正設定後の scope/予約保持・修正後の commit-only 配送・scope の単一使用と既存の rollback/失敗契約を維持する。
- [x] SQL seeder・型付き factory・一時 SQLite テスト DB の設定欠落を処理開始前に拒否する。後続/対象外環境の不正 callback を含むバッチ全体を事前検証し、0件指定でも factory の必須設定を確認する。型付き callback と検証済み T の契約、caller-owned insert/rollback 専用 fixture・環境制限と一時DBの終了処理を維持する。
- [x] 冪等処理の store/transaction/work callback 欠落を処理開始前に拒否する。型契約を保持し、callback の単一実行・終了後の後呼び出し拒否、処理完了を待たない adapter の結果拒否を追加する。型付き再送・失敗/rollback・commit 後の配送失敗の区別を維持する。
- [x] HTTP 認証/認可と名前付き policy の verifier/check/catalog/rule 欠落を登録前に拒否し、policy の Context 欠落を rule 実行前に拒否する。型付き principal と直接 verifier 指定を維持し、不正登録時の構成/ability 名の未消費・修正後の401/403/200経路、既存の取消/運用エラーと request scope を検証する。
- [x] 型付きイベント listener と監査 append/clock の欠落を Result エラーで拒否する。不正 listener でイベント名/型を予約せず、修正後の順序/型契約と fake を維持する。不正な監査設定/入力は時計/保存前に止め、HMAC・個人情報の参照値化・UTC/上限・失敗伝播と notes の認証/監査統合を検証する。
- [x] migration up/down callback とサーバー DB テスト fixture の管理用 DB/接続情報 callback 欠落を処理開始前に拒否する。既存出力の維持・新規ファイル未作成、パス確認/接続/DDL 前の検証と借用 pool の所有権・生成名/target 確認/cleanup を維持する。
- [x] `SessionManager.current` の未指定 Context を Result エラーで拒否し、`createAuthenticationCallback` で必須 Context の認証 middleware に接続する。frontend の nullable handler も `createRequestHandler` で接続する。
- [x] 残る保存先 callback・任意引数・戻り値の境界を移行し、v0.4.12 の全コア機能テストを通す。
- [x] コンパイラー生成のnon-null panic分岐だけをASTと位置情報で識別し、フレームワーク実装・コンストラクター本体・明示的assertionの集計を維持する。v0.4.12の全517件・98%基準・競合検査が通過（実装98.2%、raw89.1%）。
- [x] notes・共有cache/quota・Outbox/通知ジョブと生成EntityのCRUD・関連取得・楽観ロックをv0.4.12で通す。生成DB初期化・Repositoryの未設定値、transaction callback欠落の検証を移行する。
- [x] SQL account adapterのlease・lookup・監査設定・MFA結果のnull許容性を明示し、account notice CLIと全SQLite統合例をv0.4.12で通す。未設定値のDB/時計参照前の拒否、MFA/監査/通知の原子性と別プロセス・再起動の契約を維持する。
- [x] 公開kinmokusei-log v0.2.1・Vasest v0.1.1で標準テスト全体（SQLite/React/race・実HTTP 50件/入力検証12件）と98%基準を通す。未公開修正の差し替えを解消し、CI指定版をv0.4.12に更新する。実Vasestを通常PR用CIにも追加し、最低版v0.4.10を維持する。

## 横断的なセキュリティ強化

セキュリティは各機能の入力・権限・保存・失敗時の契約として扱い、実用例にも接続する。
実装済みの防御と運用境界は [SECURITY.md](SECURITY.md) にまとめる。

- [x] `AuthenticationLimiter` で IP / subject の二つの budget を認証前に照合する。HMAC キー、HTML / JSON の共通カウンター、並行消費、期限・保存先障害・キャンセル・拒否応答を検証する。
- [x] notes のログイン・登録・パスワード/role 変更・session 発行を制限し、制限後にパスワード処理や Cookie 発行を行わないことを HTTP で検証する。
- [x] 生成バックエンドの本文上限を 1 MiB にし、上限を超えるリクエストが handler に届かないことを検証する。notes では 16 KiB、CSP・no-store・Secure Cookie を標準にし、開発 HTTP は明示 opt-in とする。
- [x] `app.csrfMultipart` / `group.csrfMultipart` でファイル送信フォームの token を検証する。本文/part 上限・重複/file token/壊れた MIME の拒否、ディスク書き込みなしの検証と本文復元、別 session・header 優先・upload 連携を検証する。[契約](CSRF.md#multipart-upload-forms)
- [x] opt-in の `app.hsts` / `group.hsts` を追加する。直接 TLS と明示した終端プロキシだけに HSTS を付与し、IP 転送とは独立した信頼設定、曖昧な scheme 拒否、設定 snapshot とホスト全体への適用を文書化する。[契約](HTTP_POLICY.md#http-strict-transport-security)
- [x] `app.csp` / `group.csp` で構造化した CSP・report-only と request ごとの nonce を提供する。設定の不変化・header injection 拒否・nonce 分離と複数 policy での共有、ViewSet の明示的な nonce データと no-store を検証する。[契約](HTTP_POLICY.md#content-security-policy-and-nonces)
- [x] `originProtection` で unsafe method の Origin / Referer と Fetch Metadata を確認する。固定の許可 origin・厳密な header 判定・欠落時の方針、本文非読み取り・CSRF 連携・cache variation・並行判定を検証する。[契約](HTTP_POLICY.md#origin-and-fetch-metadata-protection)
- [x] `app.allowedHosts` で宛先 Host を検証する。DNS/IP/明示ポートの照合、転送 header の非信頼、自動 redirect より前の拒否、標準 server / Kernel / host 指定 TestClient と cookie 分離、本文非読み取り・並行判定を検証する。[契約](HTTP_POLICY.md#allowed-request-hosts)
- [x] notes の新規パスワード方針を15 Unicode code point 以上・1024 byte 以下にし、バイト数だけで最小長を満たす問題を防ぐ。既存の短いパスワードでのログインは維持する。
- [x] panic 時の native request / stack / panic 値のログ出力を標準で停止する。debug / release の両方で Cookie・CSRF・URL token・panic の秘密情報がレスポンスや標準エラーログに出ないことと、安全なアクセスログの維持を検証する。
- [x] `RecentAuthentication` で直近の本人確認を session / subject / credential version に結び付ける。期限・改ざん・別ログインへの転送・通常更新での再利用を拒否し、保存失敗・競合・キャンセル時は Cookie を発行しない。notes の role 変更に適用し、確認後の ID/CSRF 更新と絶対期限の維持を検証する。[契約](AUTHENTICATION.md#recent-authentication)
- [x] TOTP の標準プロファイルと `TOTPVerifier` / 原子的な counter 消費を実装する。RFC SHA-1 ベクトル、6/8桁・時刻窓・並行 replay、秘密鍵を含まない検証結果を確認する。notes の任意 MFA を HTML/JSON・再確認・パスワード変更へ接続し、別 DB 接続・再起動後の再利用防止、設定漏れでの起動拒否を検証する。[契約](MFA.md)
- [x] 160-bit の MFA リカバリーコードを生成し、subject / factor version に結び付いた digest を一度だけ消費する。notes の発行には現在の password と TOTP を要求し、コード一式と factor version を原子的に置換する。replay・別 DB 接続・再起動・旧 session 失効・保存失敗 rollback と HTML/JSON の利用を検証する。[契約](RECOVERY_CODES.md)
- [ ] Passkey、TOTP 要素のセルフサービス登録・変更・ヘルプデスク復旧と、認証強度を区別する明示的なポリシーを設計・実装する。
- [x] `SecurityAuditor` / `SecurityEventStore` で固定 schema と HMAC 参照を持つ監査イベントを定義する。notes の opt-in SQLite 監査で HTML/JSON ログイン・再確認の検証結果、別接続・再起動後の保持、保存障害時の Cookie 発行拒否、鍵設定漏れでの起動拒否を検証する。[契約](SECURITY_AUDIT.md)
- [x] notes の登録・パスワード変更・role 変更・recovery-code 再発行と監査行を同じ transaction で保存する。監査障害時の更新 rollback、登録重複時の応答、CAS・実行者権限・request origin 隔離と MFA counter 維持を検証する。[契約](SECURITY_AUDIT.md#atomic-account-mutations)
- [ ] 制限・認可イベントの集約、保持・改ざん検出と通知を実装する。
- [x] `PasswordPolicy` で Unicode 長・byte 上限と全体一致の blocklist 照合を共通化する。ローカル snapshot・保存先障害での書き込み拒否・notes の任意 corpus 読み込み・既存ログイン維持を検証する。[契約](PASSWORD_SECURITY.md)
- [x] 共有 `PasswordHasher` の全 callback に即時の並行数制限を追加する。notes の HTML/JSON・登録・重要操作・dummy/rehash は四つの枠を共有し、満杯時は計算・cookie 発行なしに503を返す。並行・error/panic 後の枠解放と HTTP の復帰を検証する。[契約](PASSWORD_SECURITY.md)
- [x] `PasswordResetBroker` で256-bit token・digest 保存・期限・credential version を結び付けた共通再設定 API を提供する。policy/hash 前の proof 検証、hash 後の期限再確認、再発行・replay・CAS・障害を検証し、SQLite の再起動/別接続の並行消費・rollback・書き込み時刻判定とネイティブ例を確認する。[契約](AUTHENTICATION.md#password-reset)
- [x] notes の SQLite 保存先と既定無効の再設定 redeem API を追加する。migration 17–18、匿名 session/CSRF・独立 IP/subject 予算・既存 hasher gate、proof/password/audit の原子的保存と rollback、session 失効・role/MFA 保持・書き込み時の期限判定、8プロセスの単一消費と restart/replay を確認する。[契約](examples/notes/README.md#redeem-a-password-reset-token)
- [x] 任意の復旧 HTML を追加し、ログイン画面の link・匿名 session/CSRF・確認入力・body 限定の厳密な field と API 共通 quota/監査へ接続する。秘密値の非再表示/非 flash 化、query/重複/未知 field の拒否、rollback、PRG/replay と Chrome desktop/mobile の実操作を検証する。[契約](examples/notes/README.md#html-password-reset)
- [x] `PasswordResetMailer` と復旧先 resolver/immutable memory snapshot を提供し、確認済みの宛先・固定 HTTPS URL・本文だけの token・期限付き transport を接続する。notes の内部接続点と fake メールからの再設定、宛先欠落/誤返却・配送失敗/曖昧成功・取消/close・再発行と resource/UTF-8 制約を検証する。[契約](AUTHENTICATION.md#private-reset-mail-delivery)
- [x] メール宛先を reset credential version に固定し、lookup 後/保存前の変更競合を拒否する。notes migration 19 に確認済み宛先の私的保存先を追加し、変更・削除・再確認と proof 失効を原子的に保存する。別接続・rollback・取消・削除後の同一宛先復元・古い snapshot の拒否を検証する。[契約](AUTHENTICATION.md#private-reset-mail-delivery)
- [x] notes の任意 SMTP 設定と私的配送 service を接続する。部分設定・無効な宛先/URL/認証/期限を起動時に拒否し、system trust / STARTTLS を固定する。起動時の未送信、呼び出し元 context・終了時取消、fake から実 redeem、loopback SMTP の TLS/失敗時 proof 保持を検証する。[設定](examples/notes/README.md#configure-private-reset-mail)
- [x] notes の本人による復旧先削除 API を session/CSRF・現在の password/MFA・既存 quota/gate へ接続し、writer 内で認証版を再確認する。宛先変更/削除と失効・監査を同時保存し、migration 20–23 の履歴保持/rollback、他人指定拒否・MFA/予備コード・監査失敗・password/factor 競合・session 維持を検証する。[API](examples/notes/README.md#remove-your-reset-address)
- [x] `RecoveryAddressBroker` / `RecoveryAddressMailer` で新規復旧先の確認待ち保存・別用途 token・期限/単一使用を実装する。notes migration 24–25 と開始/確定時の現在の password/MFA・版確認へ接続し、公開時の宛先/binding/proof/監査を同時保存する。再発行・rollback・期限・再起動・2接続6並行の認証付き単一確定・認証直後の変更競合を検証する。[契約](AUTHENTICATION.md#confirming-a-new-recovery-address)
- [x] `MailDeliveryLimiter` と所有確認の任意 JSON API を追加する。session/CSRF・現在の password/MFA の後に account/宛先/全体予算を確保し、確認待ち保存より前に拒否する。STARTTLS 設定と固定確認 URL、SQLite 共有制限/固定キー必須、失敗時の予算保持・再起動後の制限・MFA・監査 rollback を検証する。[API](examples/notes/README.md#authenticated-address-enrollment-api)
- [x] 所有確認 HTML を既存 enrollment 設定/view root へ接続し、reader の一覧 link・認証/CSRF・body-only の段階別 field・現在の password/MFA・JSON と共通の配送予算を適用する。秘密値非表示/非保存、固定 PRG と replay/rollback、Chrome desktop/mobile の実操作を検証する。[フォーム](examples/notes/README.md#html-recovery-address-enrollment)
- [x] notes の `recovery:prune` で期限切れ reset/address proof を合計件数/バッチ数の範囲で削除する。既存 DB/history/対象 schema・index を照合し、時刻を writer lock 後に判定する。有効 proof・tombstone・監査保持、部分 rollback、再発行後の利用と8プロセスCLIを検証する。[保守](examples/notes/README.md#recovery-proof-cleanup)
- [x] 旧宛先への変更/削除通知を任意設定で接続する。宛先・proof・監査と SQLite Outbox の同時保存、配送設定の固定、上限・rollback、独立ワーカーの再試行/競合・旧宛先 snapshot を検証する。[通知](examples/notes/README.md#previous-destination-notices)
- [x] 匿名再設定要求の JSON API を任意設定で追加する。HTTP では account/宛先を検索せず空202で subject/time のみを保存し、独立 dispatcher で確認済み宛先・配送予算・version 固定の発行を実行する。共有 IP/subject/全体予算、期限・容量の通知枠確保、SMTP 障害時の非再発行、MFA 設定の読込・8プロセス競合と実CLIを検証する。[受付](examples/notes/README.md#anonymous-reset-requests)
- [x] 匿名要求の HTML フォームを公開要求設定/view root に接続する。ログイン導線、body-only/CSRF、JSON 共通の受付・予算、入力非表示・固定 PRG と再読込を検証する。Chrome desktop/mobile、既知/未知の同一画面、fake worker 配送から再設定までを確認する。[フォーム](examples/notes/README.md#html-reset-requests)
- [x] 再設定完了通知を独立した任意設定で追加する。password/proof/監査と確認済み宛先 snapshot の Outbox 保存、失敗時の一括 rollback、API/HTML・MFA 保持・別接続の単一消費、配送失敗後の再試行と3種類の recovery job dispatch を検証する。[完了通知](examples/notes/README.md#reset-completion-notices)
- [x] 任意の `SQLAccountStore` で登録・password/role CAS・reset proof の保存/単一消費を SQLite/PostgreSQL/MySQL/MariaDB に提供する。明示 migration・byte 単位の主体・writer lock 後の時刻・バージョン付き session 失効・各 DB の16プロセス競合を検証する。[標準保存先](AUTHENTICATION.md#shared-sql-account-store)
- [x] 標準 SQL 保存先に確認済み再設定宛先の任意 migration を追加する。RecoveryAddressStore/PasswordResetRecipients と所有確認・削除を接続し、宛先/資格情報/proof の原子的更新、再作成時の不継承、4 DB の16プロセス確認・実セッション拒否と途中失敗 rollback を検証する。[宛先](AUTHENTICATION.md#sql-recovery-destinations)
- [x] 標準 SQL 保存先に運用者設定の TOTP を追加する。共有秘密を外部に保ち、設定 fingerprint と因子 ID・使用済みカウンターのみ保存する。設定時の資格情報/proof の原子的な失効、設定再読込時のカウンター保持、欠損/不一致拒否・4 DB の16プロセス検証と再起動後の replay 拒否を確認する。[TOTP](MFA.md#shared-sql-account-totp-storage)
- [x] 標準 SQL 保存先の MFA recovery code を追加する。fresh password/TOTP による発行・再発行、digest のみ保存、独立した世代による旧コード/旧 session の失効、TOTP ID/watermark の保持、失敗時の旧一式保持と4 DB の16プロセス単一消費を検証する。[予備コード](RECOVERY_CODES.md#shared-sql-account-recovery-codes)
- [x] 標準 SQL 保存先に TOTP の期限付き準備/復元・所有証明付き有効化/交換/解除を追加する。秘密は外部、準備 metadata は SQL に保持し、単一消費・旧予備コード/セッション失効・途中失敗 rollback・4 DB の独立16プロセス競合を検証する。[因子管理](MFA.md#sql-totp-lifecycle)
- [x] 標準 SQL 保存先に任意の原子的な変更監査を追加する。request/job ごとの `withAudit` で主体を分離し、登録・password/role/reset・復旧先・MFA とキー付き参照のみの changed event を同時保存する。4 DB の障害時 rollback・既存証明の消費保持・16プロセスの一変更一記録を検証する。[監査](SECURITY_AUDIT.md#shared-sql-account-mutations)
- [x] 標準 SQL 保存先に任意の通知 Outbox を追加する。`withNotifications` が変更・監査・秘密値を含まないイベントの配送予約を同時保存し、4 DB の共有容量・lease・再試行・失敗保持と、独立16プロセスの一意な配送を検証する。[通知](ACCOUNT_NOTIFICATIONS.md)
- [x] SQL アカウント通知の失敗メタデータ一覧・世代照合付き再投入/明示削除を追加する。旧 schema の保持付き追加 migration、失敗世代の初期化、再失敗時の古い操作拒否・稼働中ジョブ保護・容量解放と4 DB の独立16プロセス競合を検証する。[運用 API](ACCOUNT_NOTIFICATIONS.md#failed-event-administration)
- [x] SQL アカウント通知の明示 lease 延長と継続 poll API を追加する。所有者/試行数保持・期限の非短縮/非加算・期限切れ拒否、待機/配送中の取消とエラー保持、他接続の投入検知・4 DB の16プロセス延長を検証する。[ワーカー](ACCOUNT_NOTIFICATIONS.md#explicit-lease-renewal)
- [x] SQL アカウント通知の任意 entrypoint 生成と work/schema/failed/retry/discard CLI を追加する。管理 protocol・事前引数検証・環境変数の明示固定、DB 非接続の schema 出力、実 DB の世代照合と SIGTERM 後の回収を検証する。[CLI](ACCOUNT_NOTIFICATIONS.md#application-cli)
- [ ] 標準 SQL 保存先の因子自己管理画面・ヘルプデスク復旧と、確認済み/旧宛先 snapshot を持つ本人向け通知を統合する。notes の既存 repository は維持する。
- [x] 任意の `SQLiteRateLimitStore` で同一 DB を読むプロセス間・再起動後の quota を共有する。HMAC キー参照・設定不一致拒否・原子的な予算/容量判定を提供し、認証前の拒否・別接続・WAL/rollback journal・複数プロセスを検証する。[契約](RATE_LIMIT.md#shared-sqlite-store)
- [x] notes に共有 SQLite 制限を設定で接続し、HTML/JSON login・登録・重要操作・session bootstrap の枠をプロセス間と再起動後で共有する。`configure` で起動時の設定照合を行い、鍵の欠落・変更での起動拒否、保存先障害時の認証停止を検証する。[実用例](examples/notes/README.md#shared-authentication-limits)
- [x] notes に任意の SQL session / flash / 属性と安定した再確認署名鍵を接続する。別プロセスの Cookie/CSRF、再起動後の認証・一度限りの flash、本人確認 grant の session binding、logout / password 変更後の失効と、鍵不備・保存先障害での停止を検証する。[設定と契約](examples/notes/README.md#shared-sessions-and-recent-authentication)
- [x] 任意の `SessionRevocationStore` と `SessionRevoker.logoutAll` で本人の全 session を失効する。メモリと SQL の他アカウント保持、SQL 照合順序に依存しない subject 比較、並行失効、notes の CSRF・再確認・失敗時 Cookie 拒否と独立プロセスでの失効を検証する。[契約](SESSIONS.md#account-wide-session-revocation)
- [x] SQL session の `pruneBatch(context, limit)` と notes の `sessions:prune` を追加し、削除件数・実行回数を制限する。既存 DB・共有鍵を照合し、migration・アカウント初期化なしで期限切れ行を削除する。有効行保持・並行実行・途中失敗を検証する。総行数上限と実行スケジュールはアプリ所有とする。[契約](SESSIONS.md#bounded-expired-row-cleanup)
- [x] 任意の `SQLRateLimitStore` で SQLite/PostgreSQL/MySQL/MariaDB の共有 quota を提供する。明示 schema・鍵/容量固定、guard lock 後の時刻・原子的な cleanup/予算/容量、HTTP429、InnoDB 必須、各 DB の16プロセスと再起動後の拒否を検証する。[SQL adapter](RATE_LIMIT.md#shared-sql-store)
- [x] CLI・API/HTML/SQLite 生成物・notes・SQL cache/quota/account・生成account noticeのバイナリと GORM ソースに依存脆弱性チェックを追加する。検出/実行/ビルド失敗を必須 CI へ伝播し、検出された Unicode/HTTP 依存と Go runtime の下限を更新する。[検査範囲](SECURITY.md#dependency-vulnerability-checks)
- [x] 任意の `RedisRateLimitStore` で共有 quota を提供する。TLS標準・HMAC参照・明示設定・noeviction必須、server TIMEと原子的な予算/容量判定を提供する。[契約](RATE_LIMIT.md#shared-redis-store)
- [ ] fleet 全体の password-work budget を整備する。共有の固定窓quotaとは別に同時実行数・計算量を管理する。

## M1: 生成アプリと検証の整備

生成スモークのルート数・順序への依存を解消し、React プリセットに API 接続例を追加した。
標準テスト、race detector、React の本番ビルド、実 Vasest 50 ケース・km-validate 12 ケースを確認済み。
km-validate v0.2.0 の新ルールについても独立した HTTP 統合スモークで 422 / 500 応答を確認済み。
実装は [cli/generator.km](cli/generator.km)、検証は [scripts/test.sh](scripts/test.sh) を参照。

- [x] 生成スモークの契約を整理し、追加ルートを許容する。必要な health 応答や 404 / 405 の検証は維持する。
- [x] ルート追加で成功し、必要なルートの欠落・壊れた応答では失敗するケースを追加する。
- [x] React プリセットの依存関係を実際に解決し、TypeScript / Vite ビルドを確認する。
- [x] API と React の接続例を追加し、開発 proxy と本番の静的配信の責務を文書化する。
- [x] 実 Vasest / `km-validate` の統合テストを再実行し、継続実行に使う依存ソースと CI の方法を決める。

CI は React ビルド、公開 `Vasest v0.1.1` の HTTP/入力検証と `km-validate v0.3.0` の独立 HTTP 統合を自動実行する。
Vasest の取得先・full commit SHA を指定する手動 workflow も維持する。

完了条件: API プリセットへのルート追加後も標準テストが成功する。
React プリセットが生成からビルドまで成功する。実ライブラリ統合の成功・失敗伝播を確認し、
実施した検証を FEATURES とテスト行列に反映する。

## M2: 設定と運用情報の統合

型付き `RuntimeOptions`、request ID、`RequestLog` と readiness を
[kranbelk.km](kranbelk.km) に追加。生成アプリの `app/config.km` と `app/logging.km` が
kinmokusei-env / kinmokusei-log を統合する。実ライブラリ adapter と起動前の拒否まで検証済み。

- [x] 設定読み込みを独立したライブラリと連携し、型付き設定と起動時検証を提供する。
- [x] 環境変数・既定値・明示的な設定の優先順位を定義する。サーバー設定と生成アプリで同じ契約を使う。
- [x] ログライブラリとの接続口、アクセスログ、request ID と Result エラーの記録を用意する。
- [x] 外部から渡された request ID の扱い、秘密情報の除外、出力項目・ログレベルを定義する。
- [x] 単純な liveness と依存先を確認する readiness の責務を分け、必要な拡張点を用意する。

設定対象はサーバーと終了猶予。任意の業務設定や provider の一元管理は M3 の kernel へ接続する。
アクセスログは Gin のハンドラー処理を記録し、自動 redirect と後段の既定 404/405 本文は対象外。
レベル・format の変更は生成した logging module で行う。メトリクス・トレースは後続候補。

完了条件: 無効な設定では待受開始前に失敗する。正常・エラー・期限切れのリクエストを
同じ request ID で追跡できる。並行リクエストで値が混ざらず、設定やログの例に秘密情報を出さない。

## M3: 依存とライフサイクルの管理

型付きキー・明示 factory の DI、統一 `scope` 登録（DEFAULT / REQUEST / TRANSIENT / INSTANCE）、provider と kernel を実装。
詳細は [SERVICES.md](SERVICES.md)、constructor 注入の実行例は
[examples/services/main.km](examples/services/main.km) を参照。

- [x] constructor 注入を前提に、サービスの明示的な登録・解決 API を設計する。
- [x] アプリケーション kernel と service provider の登録・boot 規約を定め、標準コンポーネントを配線する。
- [x] singleton / request scope の必要性と所有者を決める。未登録・重複・循環依存の失敗契約を定義する。
- [x] 起動・終了 hook、途中の起動失敗に対する後始末、終了順序を実装する。
- [x] HTTP の drain とアプリ所有リソースの終了を統合し、終了猶予時間の配分を定義する。
- [x] コントローラー・サービスの生成テンプレートに手動組み立てと注入の実例を反映する。
- [x] 高レベルの登録モードを同じ `scope` 項目に統一する方針を確定する。登録モードを `Scope.DEFAULT` / `Scope.REQUEST` / `Scope.TRANSIENT` / `Scope.INSTANCE` とする。[方針](DESIGN.md#service-scope-の指定方針)
- [x] 統一 scope の高レベル登録 API を実装する。作成済み instance、transient の生成単位、型・nil・値と生成定義の競合、依存寿命と並行 request / job の分離を検証し、生成テンプレートと実用例を更新する。[契約](SERVICES.md#unified-scope-registration)

完了条件: 依存の不備をリクエスト処理前に検出できる。起動失敗・キャンセル・終了期限超過でも
後始末の順序とエラーがテストされる。既存の手動組み立てによる利用を維持する。

provider の全登録 → 全 prepare（起動 Context で資源取得）→ singleton の事前構築 → boot の順に処理する。起動途中の失敗は
登録に入った provider を逆順で終了する。HTTP drain と provider 終了は共通の猶予時間を使う。
request scope はキャッシュを所有し、アプリ資源は provider、リクエスト中の資源は呼び出し側が所有する。
自動 constructor 検出や native Close の暗黙呼び出しは行わない。

## M4: HTTP ポリシーと認証の連携

CORS・信頼プロキシ・セキュリティヘッダーと、型付き認証・認可の接続口を実装。
認証の契約と request scope への伝播は [AUTHENTICATION.md](AUTHENTICATION.md)、
bearer / cookie の差し替え例は [examples/authentication/main.km](examples/authentication/main.km) を参照。
rate limit の保存先・期限・容量・拒否・障害時の契約は [RATE_LIMIT.md](RATE_LIMIT.md)、
provider と IP / account 制限の例は [examples/rate-limit/main.km](examples/rate-limit/main.km) を参照。
ヘッダー / URL-encoded フォーム方式の CSRF と session 保存先の分担は [CSRF.md](CSRF.md)、
cookie 認証・request scope の例は [examples/csrf/main.km](examples/csrf/main.km) を参照。
session store・Cookie policy・idle / absolute 期限・ID と token の更新・失効は
[SESSIONS.md](SESSIONS.md)、匿名 session からのログイン・更新・ログアウトは
[examples/sessions/main.km](examples/sessions/main.km) を参照。
詳細は [HTTP_POLICY.md](HTTP_POLICY.md)、実行例は
[examples/http-policy/main.km](examples/http-policy/main.km) を参照。

- [x] 明示的な設定を持つ CORS と信頼プロキシの API を提供する。
- [x] アプリ・グループのセキュリティヘッダーと、生成アプリの標準 provider を用意する。
- [x] rate limit のアプリ・グループ適用、明示キー、保存先 adapter と上限付きメモリ実装、429 / 障害時の契約を実装・検証する。
- [x] CSRF のアプリ・グループ適用、サーバー側 session token の callback とヘッダー照合、拒否 / 障害時の契約を実装・検証する。
- [x] 認証された主体を request scope に渡し、認証失敗と認可失敗の応答を整理する。
- [x] 認証方式を選べる接続口を設計し、bearer と cookie の明示 callback を実行例・生成アプリで検証する。
- [x] cookie を使う場合の session store、SameSite、更新・失効・CSRF の契約と標準 adapter を定める。
- [x] CORS・ヘッダーのアプリ・グループへの適用順序、拒否・preflight が後続処理に到達しないことを検証する。
- [x] 認証・認可を含む適用順序と、未認証・権限不足の処理中断を検証する。

完了条件: 許可・拒否・未認証・権限不足・preflight をテストで確認できる。
cookie 認証と bearer 認証などの異なる方式を、暗黙の方式選択なしに構成できる。
cookie の標準 adapter は session の保存・更新・失効、SameSite と CSRF の契約まで検証する。
rate limit の適用範囲・保存先・拒否と障害時の契約を決め、必要な検証を完了する。

上限付きメモリ session store と Cookie adapter を実装し、通常読み取りでは Cookie を再発行せず、
更新で旧 ID / token を失効させること、絶対期限を延ばさないことを検証した。
匿名ログイン・CSRF・request scope・更新・logout の実行例と生成アプリ、race detector、
既存の HTTP / CLI / React / 実ライブラリ統合まで成功。M4 の完了条件を満たした。
任意導入の [SQL session adapter](SESSIONS.md#persistent-sql-store) と SQLite・PostgreSQL・MariaDB・MySQL の別接続間での共有検証を追加した。
追加 migration と `SQLSessionStore.flashAdapter()` で一度限りの flash も SQL に保存し、SQLite・PostgreSQL・MariaDB・MySQL の別接続間で確認した。
任意の session 属性をメモリ・SQL store に追加し、SQL は追加 migration で有効化する。`CredentialSessions` による共通 credential version 検証は M6 で追加した。`SessionRevoker` と任意の失効 adapter で本人の全端末 logout を実装した。
メモリ store の一度限りの flash は M6 で先行実装した。

## M5: 永続化と実用例

優先作業: ORM・Entity・Repository・Query Builderの実用性を先に拡充する。安全な条件検索・並び替え・件数集計、ORグループと関連先の存在条件、belongs-toの明示JOINと関連列順序、主キーcursorページングと列のDISTINCT／NOT NULL件数集計・文字列別のgrouped countは実装済み。次は汎用JOIN/projection・数値集計・関連種別の追加を進める。

`database/sql` を使う明示的な [SQL 接続・transaction 境界](DATABASE.md) を実装。
独立した [SQLite notes 例](examples/notes/README.md) で実ファイルへの CRUD、競合、rollback、再起動後の永続性を確認。
任意の [SQL backends 例](examples/sql-backends/README.md) は PostgreSQL / MariaDB / MySQL のドライバー登録、プレースホルダー、プール設定を示す。
共通の `SQLDialect` が PostgreSQL / MariaDB / MySQL / SQLite のプレースホルダー、単純な識別子引用、等価条件による CRUD 文生成、件数集計、順序付き limit/offset ページングを提供する。join・式・カーソルページングを備える本格的な query builder / ORM ではない。
PostgreSQL 14 と MariaDB 10.6・11.4 はローカルの一時 DB、MySQL 8.4 Community はローカル Compose の使い捨て DB で検証済み。
例内では履歴を記録する version 付き migration を transaction 内で適用し、失敗時の全 rollback と旧サンプル DB の取り込みを検証。
ドライバーの既定値は未決定。任意導入の [GORM adapter](ORM.md) で既存プール上のモデル・関連・ページングを使える。`make model --orm gorm` は Go の GORM モデル、Kinmokusei の import 設定、型付き CRUD repository、同じ名前空間の `belongs-to` / `has-many` 関連を生成する。`new --database sqlite|postgres|mariadb|mysql` は GORM と SQL の共通プール・設定・DI 登録・起動/終了処理を生成する。接続しないアプリは設定不要。`make entity` は class Entity の明示的なマッピングと基本 CRUD を生成する。注入された Entity Repository は request / job スコープの SQL / GORM transaction に自動参加する。
専用 provider は `prepare` で起動 Context を使って接続・ping し、singleton に公開、終了時に close する。
現行の native SQL API では repository がアプリ側で SQL と行マッピングを所有し、transaction は明示的に渡す。
高レベル API は自動管理を標準とし、必要時は別の手動 API を使う方針を 2026-10-18 に確定した。
生成した Entity Repository と `Database` の実行スコープで SQL / GORM の共通境界に参加する。従来の native API は明示管理を維持する。

- [x] 外部の永続化ライブラリとの adapter、repository、transaction の責務を定義する。
- [x] 任意導入の GORM adapter を用意し、既存 SQL プール・request Context・モデル・関連・ページネーション・GORM transaction を接続する。
- [x] native SQL transaction を同じプールの GORM session へ明示的に接続する内部 bridge を実装する。元の session と transaction の所有権を維持し、prepared statement・キャンセル・完了後の再利用拒否・並行スコープの分離を単独テストする。[契約](ORM.md#shared-native-sql-transaction)
- [x] GORM タグを持つ生成 model と Go モジュール・Kinmokusei import 設定を接続する。
- [x] 生成 model と型付き CRUD repository を接続し、PostgreSQL / MariaDB / MySQL で実行する。
- [x] 同じ名前空間の `belongs-to` / `has-many` 関連モデルの生成規約を定める。
- [x] GORM を既定 ORM とする。DB を使わないアプリには導入を要求せず、直接 SQL と adapter の交換口を維持する。[採用方針](ORM.md#default-orm-policy-planned)
- [x] SQLite の既存プールを GORM adapter に接続し、Pure Go driver で CRUD・関連・ページング・制約・再接続後の永続性・SQL との共通 transaction を検証する。CGO なしの検証も独立 CI に含める。
- [x] DB を選択した生成アプリに SQL / GORM の設定・共通プール・DI 登録を配線する。起動 Context、失敗時の切断、終了時の close、SQLite の実行とサーバー DB 用構成のコンパイルを検証する。[構成](ORM.md#database-enabled-projects)
- [x] Kinmokusei class Entity の保存・復元と基本 CRUD を GORM に接続する。`make entity` でスカラー項目の class・値 struct・型付き mapper / Repository を生成し、insert / update の区別、ゼロ値更新、欠落行の再作成拒否を検証する。nullable と明示的な関連読み込みは下記で拡張し、楽観的ロックは opt-in で実装した。[契約](ORM.md#class-entities-and-mapped-repositories)
- [x] Entity の全基本フィールドに `nullable` と native `Nullable<T>` を接続し、SQL NULL・ゼロ値・空 byte 列・JSON を区別して往復させる。
- [x] `query().with()` で同じ名前空間の belongs-to / has-many を一段読み込み、関連先も class に復元する。未読込と NULL / 空配列、双方向・自己参照、非 cascade 保存と読込情報の無効化、transaction 参加を検証する。[契約](ORM.md#explicit-relation-reads)
- [x] `make entity --optimistic-lock` で管理 version と原子的な更新・削除条件を生成する。並行更新、古い/削除済み Entity、NULL・ゼロ値、関連付き class、version 上限、競合を捕まえた transaction の rollback と commit 後配信破棄を検証する。[契約](ORM.md#optimistic-locking)
- [x] 生成Entityの `query()` にwhere/比較/IN/NULL・orderBy・first/count/exists/getと既存page/withを統合する。列の許可リスト・パラメーター化・型/容量検証・分岐の独立性・実行時transaction参加をSource契約、両対応版と4 DBのnative raceで検証する。[検索API](ORM.md#filters-ordering-and-result-methods)
- [x] Query BuilderにOR条件とグループ化を追加する。ANDの優先順位・括弧・パラメーター順序・空/null/不正グループの拒否・共有容量制限、ID/既存ORM条件の保護と並行読み取りをSource契約・両対応版・4 DBのnative raceで検証する。[条件グループ](ORM.md#or-and-grouped-conditions)
- [x] 関連先条件を `has`／`whereHas` と否定・OR系の存在検索で追加する。関連行が複数でも親の件数・ページングを維持し、関連classの取得・保存と独立して組み合わせる。複数段／自己参照・未確定データとrollback・型／容量検証を両対応版と4 DBのnative raceで確認する。[関連先条件](ORM.md#related-row-existence-filters)
- [x] 宣言済みbelongs-toの `join`／`leftJoin` と関連列の条件・順序を追加する。完全な親Entity・件数／ページングを維持し、with・保存・transactionと組み合わせる。汎用テーブルJOIN／部分projectionは別途扱う。[明示JOIN](ORM.md#explicit-association-joins)
- [x] 主キー順の `cursorPage` と型付きitems／nextCursor／hasMoreを追加する。OR／既存ORM条件の外側でseekを適用し、JOIN／with／class保存／transactionを維持する。昇順／降順・削除済み境界・不正cursorと共有容量制限を検証する。[cursorページング](ORM.md#cursor-pagination)
- [x] `countDistinct`／`countNotNull` のスカラー集計を追加する。NULL／重複／ゼロ値、JOIN／関連先条件、ORM制約とtransactionを維持し、部分Entityとして復元しない。[列の件数集計](ORM.md#column-counts)
- [x] 文字列列の `countBy(field, limit, offset)` と型付きのnullableキー／件数DTOを追加する。NULL／空文字・重複・グループ単位のページング、JOIN／OR／whereHas／transactionとJSONを検証する。[文字列別の件数](ORM.md#grouped-text-counts)
- [x] `havingCount`／`orHavingCount` の比較条件と `orderByCount` の件数順を文字列countByへ追加する。共有ノード／パラメーター上限、値のbind、キーによる同順位の整列、group専用指定の誤用拒否を維持する。[集計後の条件](ORM.md#grouped-text-counts)
- [x] 符号付き整数列の `sum`／`min`／`max` を追加する。NULL／ゼロ／負数・int64精度・範囲外エラーを区別し、WHERE／JOIN／実行時transactionを維持する。[整数集計](ORM.md#signed-integer-aggregates)
- [x] `make entity --projection` で親Entityの指定列だけを取得する型付きDTOとページ取得メソッドを生成する。既存の条件・JOIN・並べ替え・transactionと組み合わせる。[型付き部分取得](ORM.md#named-projections)
- [x] 明示的なbelongs-to JOINの関連列を型付きDTOへ追加する。別名、列型の照合、LEFT JOIN時のNULLを扱う。[関連列の部分取得](ORM.md#named-projections)
- [x] 文字列キー別の符号付き整数 `sumBy`／`minBy`／`maxBy` を追加する。NULL、int64精度、HAVING、JOINと実行時transactionを維持する。[グループ別整数集計](ORM.md#grouped-signed-integer-aggregates)
- [x] `orderByAggregate` でグループの合計・最小値・最大値を昇順または降順に並べ替える。同値とNULLの順序を揃え、整列後にページングする。[グループ別整数集計](ORM.md#grouped-signed-integer-aggregates)
- [x] `avg`／`avgBy` で数値列の平均を取得する。NULLを区別し、グループ単位の整列／ページングと既存のJOIN・transactionを組み合わせる。[平均](ORM.md#averages)
- [x] `countByInt`／`countByUint` で整数キーごとの件数を集計する。NULL・ゼロ・符号と64ビット整数の精度を維持して、整列後にページングする。[整数キー別の件数](ORM.md#grouped-integer-counts)
- [x] 整数キーごとの合計・最小値・最大値・平均を追加する。符号と64ビットキーの精度を維持し、NULL、JOIN、集計順ページングとtransactionを扱う。[整数キー別の集計](ORM.md#aggregates-by-integer-key)
- [x] ルートの文字列・整数・日時列でcursorページングする。同値を主キーで整列し、NULL境界と削除済み境界を継続できる。[cursorページング](ORM.md#cursor-pagination)
- [x] ルートの複数列でcursorページングする。列ごとの昇降順とNULL境界、明示的な主キー順、既存cursorの継続を扱う。[cursorページング](ORM.md#cursor-pagination)
- [x] 明示的なbelongs-to JOIN先の列でcursorページングする。複数段の関連やLEFT JOINのNULL境界を扱う。[cursorページング](ORM.md#cursor-pagination)
- [x] `database.table()` で任意のテーブルをINNER／LEFT JOINする。複数の等値ON条件、型付き投影、結合結果の件数・ページング、現在のtransactionに対応する。[汎用JOIN](ORM.md#table-joins)
- [x] `make entity --many-to-many` で中間テーブルを宣言し、型付き `with()` と `whereHas`／関連存在条件で読み込めるようにする。[多対多の読み込み](ORM.md#many-to-many-relation-reads)
- [x] Repositoryから中間テーブルの追加・解除・一括置換を扱えるようにする。親と対象IDの確認、同一親の更新の直列化、途中失敗時の全体rollbackを検証する。[多対多の更新](ORM.md#many-to-many-link-updates)
- [x] Entity Repository の標準関連読み込みを共通の `query().with("team")` に揃える。CRUD/query の Context 引数を除き、request/job スコープから取得する。query の分岐・再利用、関連名の正規化、実行時の transaction 参加・キャンセル・終了後の再利用拒否を検証する。[契約](ORM.md#explicit-relation-reads)
- [x] 名前空間ごとの生成 read class で複数段の belongs-to / has-many を型付きで復元する。双方向・自己参照、NULL / 空配列、読込済み判定、ページング・JSON、関連先の保存と楽観ロック、transaction 参加を検証する。関連パスは問い合わせ前に検証し、最大8段・64パスに制限する。[契約](ORM.md#explicit-relation-reads)
- [x] transaction は自動管理を標準、必要時に手動管理を選べる方針とする。自動管理内の明示 commit や commit の return は要求しない。[設計方針](DESIGN.md#transaction-の管理方針)
- [x] Kinmokusei の高レベル transaction API と手動管理 API を実装する。`Result` の失敗・例外・panic・キャンセル、手動管理の確定忘れと完了後操作、commit / rollback 失敗、commit 後配信の契約を検証する。[契約](DATABASE.md#transaction-management-for-generated-applications)
- [x] 注入された Entity Repository を同じ実行スコープの transaction に参加させ、操作ごとの native transaction 引数なしに SQL / GORM を統合する。並行 request / job の分離と、入れ子・同一スコープ内の並行処理の契約を定義・検証する。
- [x] `requestContext()` を DB 呼び出しへ伝播し、期限・キャンセル時の挙動を確認する。
- [x] DB 接続の起動・終了を M3 のライフサイクルに接続する。
- [x] 接続上限と寿命を型付きオプションで起動時に検証・適用する。
- [x] 方言別の安全な識別子引用と、等価条件による基本 CRUD 文生成を提供する。
- [x] 条件付き件数集計と順序付き limit/offset ページングを提供し、3 種の実 DB で検証する。
- [x] SQLite 実用例で version 付き migration の再起動・不一致・失敗時 rollback を検証する。
- [x] PostgreSQL と MariaDB の実 DB で CRUD・楽観的競合・rollback・キャンセルを検証する。
- [x] MySQL Community 8.4 の実 DB で CRUD・楽観的競合・rollback・キャンセルを検証する。
- [x] 任意の SQL migration に golang-migrate を選び、`make migration` / `migrate` / `migrate:rollback` / `migrate:status` を CLI に接続する。[操作と制約](MIGRATIONS.md)
- [x] `make migration` の宣言的なフィールド・`belongs-to` 指定から PostgreSQL / MariaDB / MySQL の新規テーブル SQL と rollback を生成する。
- [x] SQLite 用の新規テーブル SQL pair を生成し、実 migration tool による適用・rollback・再適用、既定値・制約と失敗時の DDL rollback をフレームワークから独立して検証する。SQLite blueprint / alter 生成は未対応。
- [x] `make migration --blueprint` で `.km` ファイル内の `createTable`・列メソッド・`belongsTo`・`dropTable` から番号付き SQL を生成し、`migrate:compile` と実行前コンパイルを提供する。現状は1版につき新規テーブル1つ。
- [x] `--blueprint --alter` で既存テーブルの列・索引・外部キーの追加/削除と列・テーブル名変更を `up` / `down` のメソッドとして記述できるようにする。
- [x] 新規列の `defaultString`・`defaultInteger`・`defaultBoolean`・`defaultCurrentTimestamp` を型検証して方言別 SQL に変換する。
- [x] 既存列の既定値設定・解除を `alterTable` の型付きメソッドで記述できるようにする。
- [x] 既存テーブルの複合インデックス・複合一意インデックスを、名前付きの `indexColumns` / `uniqueColumns` / `dropNamedIndex` で記述できるようにする。
- [x] 新規テーブルの blueprint でも `indexColumns` / `uniqueColumns` を使用し、`CREATE TABLE` 後に複合インデックスを作成できるようにする。
- [x] 新規テーブル blueprint の `id()` と `timestamps()` を選択式にし、`compositePrimaryKey()` で中間テーブルを SQL 手書きなしに定義できるようにする。
- [x] `make model --orm gorm --migration` で同じフィールド・関連指定からモデル・repository・新規テーブル migration を生成する。
- [x] アプリ所有の `SQLSeed` / `runSQLSeeds`、`make seeder` / `db:seed` と再実行可能な SQLite 実用例を用意する。[操作と制約](SEEDING.md)
- [x] seed に環境タグ付きの選択 API と必須の CLI 環境指定を追加し、開発用データの本番実行を防ぐ。[操作と制約](SEEDING.md)
- [x] seed の環境選択・再実行・失敗時 rollback を PostgreSQL / MariaDB / MySQL の使い捨て実 DB で検証する。[検証例](examples/sql-backends/README.md)
- [x] migration の配布前 SQL 照合、コンパイル済み SQL の読み取り専用実行、障害時の確認・復旧手順を整える。[運用手順](MIGRATIONS.md#deployment-and-recovery)
- [x] 成功したテスト作業も commit しない、Context 対応の rollback 専用 transaction helper を用意する。
- [x] `SQLFactory<T>` と `withSQLTestFactory` で、型付きテストデータ生成・保存・検証を rollback 専用 transaction に閉じ込める。[仕様](DATABASE.md#typed-test-fixtures)
- [x] SQLite では `createSQLiteTestDatabase` で専用の一時 DB を作り、名前付き schema migration を transaction 内で適用して終了時に削除する。[仕様](DATABASE.md#typed-test-fixtures)
- [x] PostgreSQL / MariaDB / MySQL でも `createSQLServerTestDatabase` がランダム名の DB を作り、既存の `kranbelk migrate` で migration ファイルを適用し、終了時に削除する。[仕様](DATABASE.md#typed-test-fixtures)
- [x] バインディング、検証、サービス、永続化、エラー応答、HTTP テストを含む CRUD の実用例を作る。

完了条件: 成功・入力エラー・競合・DB 障害・rollback・キャンセルを実用例で確認できる。
DB を使わないアプリに、永続化ライブラリの設定を要求しない。

## M6: ビューとフォーム

アプリとグループで共有する [名前付きルートと URL 生成](ROUTES.md) を実装。
Result 登録、重複名の拒否、パラメータのエスケープ、実行例まで確認済み。
標準 `html/template` を使う [ViewSet](VIEWS.md) はレイアウト・部品・ページを合成し、描画失敗時は未送信のまま Result エラーを返す。
メモリ session store の [flash](SESSIONS.md#one-shot-flash-values) は POST 後 redirect で一度だけ取得でき、ID 更新時に引き継ぐ。
[SessionFlashStore とフォーム用 helper](FORMS.md) は保存先の交換と型付きフィードバックの一度限りの復元を提供する。
[画面付きフォーム例](FORMS.md) は名前付きルート、フォーム CSRF、入力値・エラーの一度限りの復元、成功通知を HTTP で検証する。
[SQLite notes 例](examples/notes/README.md) は同じ repository の JSON API と HTML CRUD を提供し、ログイン、DB 保存・版競合・フォームの失敗と成功を確認する。

- [x] テンプレートの標準 adapter、view / layout / component の規約と HTML エスケープを定義する。
- [x] 名前付きルートと URL 生成を提供し、redirect の実行例で同じルート名を使う。
- [x] `Route.name`・`Context.routeName()`・`RequestLog.routeName` と生成 CLI / JSON ログを接続する。HTTP method ごとの名前、匿名・404/405、エラー・中断、入力値との分離と並行 request を検証する。[契約](ROUTES.md#route-metadata)
- [x] `urlForQuery` で名前付きルートに query を付与し、`queryAll` で繰り返し値を読む。path/query の分離、並び順と空値、byte/件数/展開後サイズの上限、予約文字の escaping、配列の分離、実 HTTP / redirect と source 実用例を検証する。[契約](ROUTES.md#query-parameters)
- [x] 名前付きルートの終端 `*path` を `urlFor` / `urlForQuery` へ接続する。階層単位の escape、native の先頭 `/` と root/trailing slash、曖昧値・dot 区間の拒否、区間/byte/展開後上限、実 HTTP・redirect・並行生成と source 実用例を検証する。[契約](ROUTES.md#catch-all-paths)
- [x] メモリ session store に上限付き・一度限りの flash 値を追加し、更新・失効・並行取得と POST 後 redirect を検証する。
- [x] URL-encoded HTML フォームの hidden token を CSRF middleware で検証し、本文の上限・重複・query との分離を確認する。
- [x] HTML 画面とフォームから名前付きルートを使い、URL の手書きをなくす。
- [x] 入力失敗後のリダイレクトで値と検証エラーを flash から一度だけ復元し、HTML エスケープと session 分離を確認する。
- [x] SQLite notes の同一データを HTML と JSON API から CRUD し、フォーム CSRF と楽観的競合を検証する。
- [x] SQLite notes の HTML / JSON CRUD を認証済み session に限定し、ログイン時の ID・token 更新、logout、401 / 403、別 session の CSRF 拒否を検証する。
- [x] flash の汎用 adapter と型付きフィードバック helper を追加し、入力値・エラー・通知を一度だけ復元する。任意の session 属性は M4 の store 拡張として実装した。
- [x] フォームの入力 DTO・検証・CSRF・成功後 redirect を再利用できる手順にする。型付き Request ラッパーと既存 CSRF / flash を[画面付き例](FORMS.md)で接続した。
- [x] 任意導入の `MessageCatalog` で `Accept-Language` による locale 選択、英語・フランス語・日本語の基本複数形、フォーム検証メッセージと通知の翻訳を接続する。[仕様](LOCALIZATION.md)
- [x] 型付き `PolicySet<T>` に能力名と判定 callback を登録し、未登録の能力は拒否、障害は伝播する。`authorizeAbility` で同じ規則を bearer / cookie の両ルートで利用する。[仕様](AUTHENTICATION.md#named-policies)
- [x] SQLite notes 例で管理者・閲覧者アカウントを SQL に保存し、パスワード照合、`PolicySet<Session>` による HTML / JSON CRUD の読み書き分離、再起動・役割変更・障害を検証する。[実用例](examples/notes/README.md)
- [x] 共通の `PasswordHasher` 契約と任意の PBKDF2-HMAC-SHA256 adapter を提供する。保存形式・強度設定・計算量上限・定時間比較・再ハッシュ判定を定義し、既存 notes ハッシュ、失敗ログイン、成功時の旧ハッシュ更新と競合時の上書き拒否を検証する。[仕様](AUTHENTICATION.md#password-hashing)
- [x] 共通 `PasswordChanger` と credential-bound session を提供する。現在パスワード・アプリの方針・原子的な比較更新、複数端末の旧セッション拒否、ログイン競合、別 subject への binding 転送拒否、DB 障害時の logout を notes の HTTP / SQLite と単体・race テストで検証する。[仕様](AUTHENTICATION.md#password-changes)
- [x] 共通 `AccountRegistrar` と登録 store 契約を提供する。登録ポリシー → ハッシュ → 原子的な新規作成を接続し、重複・並行登録で既存資格情報や役割を変更しないことを検証する。notes の opt-in HTTP 登録、CSRF、reader 固定、権限注入拒否・再起動後ログインを確認する。[仕様](AUTHENTICATION.md#account-registration)
- [x] 共通 `AccountRoleChanger` と版付き role store を提供する。必須の許可判定・role 検証・原子的な比較更新を接続し、並行変更、古い版、許可/保存障害を検証する。notes の管理者専用 HTTP API、CSRF・自己変更拒否、SQL 内の実行者権限再確認、既存ログインの権限反映、旧 DB 移行・再起動を検証する。[仕様](AUTHENTICATION.md#account-roles)
- [ ] 標準 SQL アカウント保存先に、列挙耐性と配送予算を持つ公開再設定要求の非同期受付を接続する。確認済み宛先と私的 mailer は接続済み。共通再設定 broker と notes の任意 redeem API/HTML は実装済み。notes 例の初回アカウント登録は起動時の環境設定で行う。複数 role・role カタログ・監査保持と通知の方針はアプリ所有とする。

完了条件: フォームの初期表示・入力失敗・入力復元・保存・redirect・flash を機能テストで確認できる。
未認証・権限不足・CSRF 拒否・HTML エスケープ・locale 切替を検証する。
API アプリにテンプレートや session の設定を必須にしない。

## M7: 状態・ファイル・イベント

- [x] cache の基本操作、TTL、名前空間、標準メモリ store と交換可能な adapter を用意する。[API と制約](CACHE.md)
- [x] 任意の `SQLiteCacheStore` を既存 `CacheStore` に接続する。schema 適用と容量の設定を明示し、共有上限・TTL・再起動後の保持・読み取り専用 hit、WAL/通常 journal の並行処理と16プロセス/HTTP 実用例を検証する。[契約](CACHE.md#shared-sqlite-cache)
- [x] 任意の `SQLCacheStore` を既存の CacheStore に接続し、SQLite/PostgreSQL/MySQL/MariaDB の容量・TTL・binary identity・取消/失敗・設定照合・16プロセス/再起動を検証する。明示 schema・InnoDB・READ COMMITTED と writer lock 後の時計、読取専用の get・close の所有権を維持する。[契約](CACHE.md#shared-sql-cache)
- [x] 任意の `RedisCacheStore` を共通 CacheStore へ接続する。TLS標準・証明書/認証/ACL・境界/破損値・期限/取消・prefix分離・16プロセス共有を実Redis/raceで検証する。再試行と接続数を制限し、native TTLと論理ns期限の契約を文書化する。[契約](CACHE.md#shared-redis-cache)
- [x] 交換可能な storage 契約と、`os.Root` によるローカル保存・取得・削除・URL 生成を用意する。[API と制約](STORAGE.md)
- [x] `validatedUploadRequest` で `Context.uploadBytes`・入力検証・`StorageStore.put` の統合手順を提供する。大容量向け streaming は別途判断する。[仕様](REQUEST_VALIDATION.md)
- [x] 型付きイベント dispatcher、listener の登録、実行順序と失敗の伝播を定義する。[API と制約](EVENTS.md)
- [x] `withTransactionEvents` で transaction 内の登録と commit 後の実行を区別し、rollback・commit 失敗時は破棄する。[仕様](EVENTS.md)
- [x] cache / storage / event の独立した fake を提供し、TTL・失敗注入・保存内容・配信内容を既存 API 経由で検証する。[cache](CACHE.md)・[storage](STORAGE.md)・[event](EVENTS.md)

完了条件: 期限切れ・I/O 失敗・不正パス・listener 失敗・transaction rollback を検証する。
store を交換してもアプリ側の主要 API を維持し、リソースをライフサイクルで終了できる。

## M8: ジョブと通知

- [x] 型付き `runBatch<T>` で直列の分割読み取り、上限付き並行処理、失敗時の取消と終了待ちを提供する。既存の生成 Repository とチャンク単位のトランザクションで利用できる。[仕様](QUEUE.md#parallel-batches)
- [x] `runBatchWithProgress` で完了件数を順に通知する。`LiveFeed<T>` で最新の状態を複数のSSE接続に共有し、遅い接続を待たずにバッチを継続できる。[仕様](README.md#sharing-batch-progress)
- [x] `SharedLiveFeed<T>` でワーカーとWebプロセスを共有キャッシュ経由で接続する。最終状態とTTL、プロセスあたり1つのrelay、重複した読み取りの抑制を提供する。[仕様](README.md#sharing-progress-across-processes)
- [x] `runSQLiteBatch` でチャンクの更新と処理済みIDを同じトランザクションで確定する。強制終了後は同じキーで最後の確定位置から再開する。[仕様](QUEUE.md#resumable-sqlite-batches)
- [x] 生成 `Database.runSQLiteBatch` を既存のRepositoryスコープに接続する。SQL APIとチェックポイントを共有し、コミット後の通知失敗から再開できる。[使い方](QUEUE.md#using-generated-repositories)
- [x] PostgreSQLの再開可能バッチをSQL APIと生成Repositoryに接続する。Read Committedとチェックポイント行ロックを使い、同じキーの処理を直列化する。[使い方](QUEUE.md#resumable-postgresql-batches)
- [x] MariaDB / MySQLの再開可能バッチをSQL APIと生成Repositoryに接続する。InnoDBの行ロックで同じキーを直列化する。[使い方](QUEUE.md#resumable-mysql-and-mariadb-batches)
- [x] `runSQLBatchJobStep` で業務更新・チェックポイント・次のOutboxジョブを同時に確定する。同じジョブが再配送されても確定済みのチャンクを再処理しない。[使い方](QUEUE.md#continue-a-batch-through-the-sql-outbox)
- [x] `database.batchProgress(runKey)` と `readSQLBatchProgress` で、バッチを起動せずに確定済みの位置と件数を取得する。[使い方](QUEUE.md#read-committed-batch-progress)
- [x] `batch:status` で確定済みの進捗をJSONで照会し、`batch:schema` でDBに接続せずチェックポイントDDLを出力する。[使い方](QUEUE.md#batch-administration-commands)
- [x] `database.batchPage` と `batch:list` で、完了状態を絞り込み、実行キーをカーソルにして確定済みのチェックポイントを一覧する。[使い方](QUEUE.md#batch-administration-commands)
- [x] `database.batchStatuses` で、指定した最大100件の実行キーの確定済み進捗を1回のクエリで読み、未開始の実行も指定順に返す。[使い方](QUEUE.md#read-committed-batch-progress)
- [x] `batch:statuses` で同じ一括照会をCLIから実行し、指定順のJSON配列を返す。[使い方](QUEUE.md#batch-administration-commands)
- [x] `SQLBatchProgressFeed` で、別プロセスのワーカーが確定した進捗を同じDBから読み、1つのポーリング処理で複数のSSE接続に配信する。[使い方](QUEUE.md#stream-committed-batch-progress)
- [x] `installSQLBatchProgressFeed` をKernelの起動・停止に接続する。HTTPの停止待ちに入る前にSSEを終了し、DBプールの解放前に監視処理の終了を待つ。[使い方](QUEUE.md#stream-committed-batch-progress)
- [x] 完了後に接続したクライアントにもバッチの最終状態をSSEで配信する。最終イベントのIDを返した再接続にHTTP 204を返す。[使い方](QUEUE.md#stream-committed-batch-progress)
- [x] `SQLBatchStatusesFeed` で指定したバッチの進捗を一度に読み、複数の閲覧者へ配信する。選択した全件が完了した時点で最終イベントを送る。[使い方](QUEUE.md#stream-progress-for-selected-batches)
- [x] 単一・複数のSQLバッチ進捗配信で `pauseWhenIdle` を設定できる。閲覧者が戻ったときは確定済み進捗を読み直し、保持した最終イベントは再配信できる。[使い方](QUEUE.md#pause-progress-polling-while-idle)
- [ ] 再開可能バッチを同一データで性能比較する。
- [x] `JobQueue` adapter、上限付きメモリ FIFO、名前付き worker 実行、キャンセル・close 時の待機解除を実装する。
- [x] worker 内の試行回数上限・指数 backoff・メモリ失敗記録と、キャンセル時の中断を実装する。
- [x] queue fake の投入履歴・障害注入、SQL commit 後のジョブ投入と rollback 時の破棄を実装する。
- [x] 固定間隔タスクの登録・起動、同一インスタンス内の重複抑止、fake clock を実装する。
- [x] 任意 `CronTaskScheduler` で5項目cron式・明示タイムゾーン・次回日時/稼働metadata・fake clockを提供する。夏時間/うるう日・重複抑止・取消/close/panicを検証し、既定無効の独立moduleとしてCIと脆弱性ゲートへ接続する。[契約](CRON.md)
- [x] `make scheduler --backend interval|cron --timezone` と標準 `schedule:list/work` を接続する。登録hook・空/期限到来metadata・Taskクラス・env事前検証・上書き拒否・signal/強制終了を生成物で検証する。[CLI](CRON.md#application-entrypoint)
- [x] `make scheduler --lease redis` からinterval/cron workerの共有leaseを生成する。work時の取得後登録・standby待機・once競合時のskip・Redis非接続のlistと入力拒否、取消/所有権喪失/強制終了を両対応版の実Redis/TLS/raceで検証する。[契約](REDIS_LEASES.md#generated-scheduler-workers)
- [x] 任意 `RedisLeaseStore` で単一Redis authorityの共有leaseを提供する。所有token付き取得/更新/解放・独立期限監視・取消/終了待ち・TLS/noeviction・16プロセス競合/強制終了回復を検証する。schedulerのrun callbackへ接続可能とし、fencing/HAの制約を明示する。[契約](REDIS_LEASES.md)
- [x] mail / 通知 channel の交換可能な契約、mail channel、送信履歴と障害注入の fake を実装する。
- [x] STARTTLS 必須の SMTP transport と、実サーバー相当の TLS 統合テストを追加する。
- [x] 名前付き notification channel の登録・選択と、上限付き text テンプレートを提供する。
- [x] `make job`、生成した `app/worker.km` / `app/scheduler.km` と `queue:work` / `schedule:work` を提供する。`--once`、終了シグナル転送、猶予超過・二度目のシグナルによる強制停止を定義する。[worker](QUEUE.md#worker-command)・[scheduler](SCHEDULER.md#scheduler-command)
- [x] `SQLiteJobOutbox` で業務更新と job の同時保存、期限付き claim、owner token による acknowledge/retry、保存済み試行数・failed 状態・件数上限を提供する。再起動・別接続・同時投入/取得・配送後 ack 障害・期限切れ・キャンセル・通知 Dispatcher への接続を実 DB/race で検証する。[契約](OUTBOX.md)
- [x] `SQLiteJobOutbox.run` と `outbox:work` / `outbox:schema` を提供し、SQLite project に専用 entrypoint を生成する。migration 所有権を維持し、空の `--once`、継続 poll、共有 DSN、独立プロセスへの配送と停止・強制終了後の回復を検証する。[契約](OUTBOX.md#polling-worker-and-cli)
- [x] SQLite Outbox の失敗メタデータ一覧と世代照合付き手動再投入を API / `outbox:failed` / `outbox:retry` で提供する。本文・稼働中の lease token を一覧に含めず、競合・古い再投入・旧 entrypoint の誤実行を防ぐ。[運用契約](OUTBOX.md#failed-job-inspection-and-manual-replay)
- [x] `SQLiteJobOutbox.renew` で有効な所有者の lease を明示延長する。token・試行回数を保持し、期限の短縮や加算を避ける。claim / renew / acknowledge / retry の時刻を writer lock 後に取得し、待機中の期限切れ・キャンセル、並行更新・破損/保存障害と source 実用例を検証する。[契約](OUTBOX.md#explicit-lease-renewal)
- [x] 任意の `SQLJobOutbox` で SQLite/PostgreSQL/MySQL/MariaDB の汎用ジョブを同時保存・lease配送する。共有容量counter・明示設定・InnoDB必須、retry/renew/failed世代と削除、4 DBのrace・独立16プロセスを検証する。[契約](OUTBOX.md#portable-sql-job-outbox)
- [x] `make outbox --backend` と既存 `outbox:*` で任意SQL Outboxを生成・実行・管理する。DB非接続schema、明示migration・容量照合、世代付きretry/discard、旧protocol保持と生成物の実行/raceを検証する。[CLI](OUTBOX.md#portable-outbox-cli)
- [ ] 外部 broker の標準 queue adapter を提供する。
- [x] メモリ worker のインライン retry と、SQLiteOutbox の保存済み試行数・固定遅延・failed 保持・lease/キャンセル・重複配送と配送先 idempotency ID の契約を定義する。[契約](OUTBOX.md)
- [x] 任意SQL Outboxの `deliverOneWithHeartbeat` / `runWithHeartbeat` で自動lease延長を提供する。最大実行時間・独立した期限監視、延長失敗/所有権喪失時の取消とack/retry抑止、callbackと更新処理の終了待ちを定義する。[契約](OUTBOX.md#automatic-sql-lease-renewal)
- [x] `outbox:work --heartbeat auto|duration --job-timeout` で自動lease延長を明示選択する。capability確認・事前引数検証・環境変数固定と、生成物のlease相対検証・timeout/再取得・正常signal終了を提供する。[CLI](OUTBOX.md#heartbeat-options-for-the-cli)
- [x] 任意SQL Outboxの `runDraining` / `deliverOneDraining` とCLIの `--heartbeat --drain` で、停止時に取得を止め、受理済み配送だけを自動延長・最大実行時間・所有権確認の下で完了する。CLIの猶予超過・二度目の停止での強制終了を維持する。[契約](OUTBOX.md#draining-an-active-sql-delivery-on-shutdown)
- [x] 標準SQLiteと任意SQL Outboxの `outbox:work --max-jobs` / `--stop-when-empty` を提供する。ack成功件数・配送可能な空poll・待機/取消・heartbeat/drain・旧entrypoint拒否と起動前検証を統一する。[契約](OUTBOX.md#bounded-batches-with-the-cli)
- [ ] 外部 broker の dead-letter 運用と終了方針を整備する。
- [x] 生成 entrypoint と `schedule:work` で定期実行の登録・起動方法を定義する。同一インスタンス内の重複抑止に限定し、複数 CLI プロセスは単一起動またはアプリ所有の leader lock を必要とする。[仕様](SCHEDULER.md#scheduler-command)
- [x] `createHTMLMailMessage` と任意の `htmlBody` で text 代替付き HTML mail を送信する。UTF-8・本文上限・既存のヘッダー検証を維持し、multipart/alternative、TLS 統合・部分出力の失敗・fake の snapshot を検証する。[仕様](NOTIFICATIONS.md#html-mail-with-a-text-alternative)
- [x] `HTMLMailTemplate` / `createHTMLMailTemplate` で件名・text・HTML を同じ `{{name}}` 値で描画する。HTML 文脈別エスケープ、入力・展開・出力上限、並行描画、部分メールの拒否と既存 SMTP/fake への接続を検証する。既知の標準エスケーパー問題に合わせ、HTML template / ViewSet は修正済み Go runtime を要求する。[仕様](NOTIFICATIONS.md#html-mail-templates)
- [x] `htmlMailNotificationChannel` で既存通知の title / body / recipient を HTMLMailTemplate へ渡し、標準 queue / SQLite Outbox の worker から描画・送信する。v1 payload を維持し、rollback・送信失敗・再試行・再起動と worker 所有の layout を検証する。[仕様](NOTIFICATIONS.md#html-notification-channel)
- [x] `MailAttachment` / `createMailAttachment` と `MailMessage.attach` で、所有済み byte 列から件数・容量・名前・MIME 型を検証して添付する。text / HTML の mixed MIME、base64、Unicode filename、TLS 統合・部分出力失敗・fake の snapshot を検証する。[仕様](NOTIFICATIONS.md#mail-attachments)
- [ ] inline image / Content-ID、ストリーミング添付が必要かを実用例で判断する。
- [x] queue / mail / notification / 時間の fake と、投入・送信内容を検証する helper を用意する。条件付きの正確な件数・未投入/未送信、独立 snapshot とロック外 matcher、入力不備・記録内容を出さないエラー、並行検証を確認。HTTP → worker → 通知と fake clock の実行例を提供。[契約](TESTING.md)
- [x] 保存の commit 後に通知ジョブを投入する SQLite 実用例を追加する。[API と制約](QUEUE.md)・[実行テスト](scripts/test_notification_jobs.sh)

完了条件: 実サービスなしで投入・送信の機能テストを実行できる。
adapter の統合テストで実行・再試行・失敗・終了を確認する。
request が終了してもジョブは独立した Context で管理される。

## M9: フルスタックの開発体験

- [x] `serve --watch` で backend source の変更検出・保存の集約・直列 build と再起動を提供する。初回/再 build 失敗後の編集待ち、build 中の変更、終了シグナル・猶予と失敗伝播、監視範囲・上限を検証する。[契約](DEVELOPMENT.md)
- [x] `assets:build` と `build --frontend` で frontend の script 検証・明示 build と backend への順序付き接続を提供する。失敗時の後続抑止、ステップ間も保持するキャンセル、猶予付きの終了、実 npm と相対 tool path を検証する。[契約](DEVELOPMENT.md#frontend-asset-builds)
- [x] FrontendBundle で公開 build 出力の不変 snapshot と明示的な page / asset 配信を提供する。HTTP 条件付き応答・Range、hidden / map の除外・symlink 拒否、byte / 件数上限、Result fallback と API の共存を検証する。[契約](FRONTEND.md)
- [x] React preset に `app/frontend.km` と明示 opt-in の Bundle 配線を生成する。`.env` / process の優先順位、既定 JSON の維持、Result による登録・起動・一覧/smoke の失敗伝播、API / provider middleware の共存を検証する。[契約](FRONTEND.md#generated-react-applications)
- [x] `serve --frontend` / `serve --watch --frontend` で API と frontend の dev script を同時起動する。backend だけの再起動、独立終了時の peer 停止、build 中キャンセル、共有した終了猶予と二度目のシグナルを検証する。直接の子プロセスを管理し、各 tool が孫プロセスの終了を所有する。[契約](DEVELOPMENT.md#frontend-development-server)
- [ ] 各領域の生成・migration・seed・worker・定期実行を同じ CLI 規約で提供する。
- [x] `JobWorker.runJobs` と `queue:work --max-jobs` で件数を制限したworker実行を提供する。再試行の数え方・未取得ジョブ保持・取消/失敗伝播、引数の事前拒否・旧entrypointの拒否・環境変数上書きと既存シグナル終了を検証する。[契約](QUEUE.md#worker-command)
- [x] `make request --fields` で型付き JSON class と fresh raw DTO・入力 adapter を生成する。厳密な JSON 境界、scalar 型/range、業務 validation の分離、名前・上限・上書き保護を検証し、生成 SQLite 実用例で利用する。[使い方](REQUEST_VALIDATION.md#generate-a-typed-json-request)
- [x] `make request --source query|form|uri` で入力元別の scalar adapter を生成する。本文/query/path の分離、宣言 field の重複・変換失敗・非有限 float の拒否、body limit・CSRF 併用と既定 JSON の維持を検証する。[契約](REQUEST_VALIDATION.md#generate-form-query-and-uri-requests)
- [x] `TaskScheduler.snapshot` と `schedule:list` で登録順の名前・間隔・次回予定・実行中フラグを取得する。期限済み callback の非実行、状態の不変・独立コピー、並行アクセス、旧 entrypoint 拒否と work/list の環境分離を検証する。[契約](SCHEDULER.md#inspecting-registered-schedules)
- [x] `make task` で名前空間付きの定期処理クラスを生成し、`schedule:work` と同じ規約で接続する。未実装時の失敗、キャンセル・期限切れの伝播、fake clock での期限前/後の実行と既存ファイルの保持を検証する。[使い方](SCHEDULER.md#scheduler-command)
- [x] 開発用 request profiler の有界 metadata 収集を実装する。明示 development のみ・既定無効、既存ログとの併用、静的 route/name と所要時間、ID/URL/本文/例外の非保存、snapshot 分離・並行アクセス・clear/close を検証する。[契約](PROFILING.md)
- [x] `RequestProfiler.renderHTML` で既定無効・明示 development の collector からオフライン HTML レポートを生成する。固定 schema、文字列エスケープ、外部読み込み/JavaScript なし、最大件数と並行生成、Chrome の desktop / narrow 表示を検証する。[契約](PROFILING.md#offline-html-report)
- [x] `RequestProfiler.handler` で明示的な認証付き HTTP inspector を提供する。development 有効化・実接続/Host の loopback・browser context を照合し、no-store/CSP・無効化後の404・診断リクエストの統計除外とアクセスログの維持を検証する。再読み込みで最新 snapshot を表示する。[契約](PROFILING.md#authenticated-loopback-http-inspector)
- [x] `RequestProfileHTTPOptions` で2〜60秒の明示的な自動更新を提供する。更新ごとの認証、単一の pending request、非表示タブの休止と abort、5秒 timeout・認証切れ・redirect・不正応答・close での停止、nonce CSP と最新表示/統計除外を本体と実 Chrome desktop/mobile で検証する。[契約](PROFILING.md#automatic-updates)
- [x] `DevelopmentErrorPage` を `onError` に接続し、明示 development・loopback・認証・HTML 優先時だけアプリが選んだ診断文と静的 route を表示する。既定/production・JSON・拒否/キャンセル/formatter 障害・close は汎用500、エスケープ/出力上限・no-store/CSP・既存ログ/profiler・並行停止を本体/race・ネイティブ例・Chrome desktop/mobile で検証する。raw 例外・stack・入力は自動公開しない。[契約](DEVELOPMENT.md#authenticated-development-error-pages)
- [x] `TestClient.actingAs` / `asGuest` と明示的な `createTestAuthenticator` で認証付き機能テストを提供する。クライアント・並行 request の分離、認可・DI・CSRF・本文上限、処理後の参照解放、実 HTTP の偽装拒否と型契約を検証する。[契約](TESTING.md#authenticated-requests)
- [x] DB、イベント、queue、mail、時間の helper を生成した SQLite API アプリの機能テストで統合する。型付き入力・複数 Entity の rollback・commit 後の配信保留・mail retry・時計による定期実行を検証する。[実用例](examples/feature-workflow/README.md)
- [ ] API / HTML / React のプリセットと、基本・中規模の実用例を整備する。
- [x] `new --preset html` で ViewSet・レイアウト・型付き page data と Result controller、JSON health、script なしの CSP と no-store を生成する。入力エスケープ・起動 snapshot、テンプレート欠落・構文不正時の起動/一覧/smoke 拒否と実 HTTP を検証する。[使い方](VIEWS.md#generated-html-application)
- [x] 生成した SQLite API アプリで「認証 → 入力 → 保存 → ジョブ → 通知」を通すチュートリアルと継続テストを追加する。[手順](examples/feature-workflow/README.md)
- [x] HTML / SQLite の生成アプリで session・CSRF・入力復元から Entity 保存・所有者確認付き結果画面・通知まで接続する。API とサービス/ルールを共有し、rollback・配信/flash 障害・logout・情報非公開を機能テストで確認する。[手順](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
- [x] React / SQLite にも共通サービスで「認証 → 入力 → 保存 → 通知」を接続する。cookie JSON/CSRF・文字列 ID・所有者 receipt・配信保留と不明な保存結果の画面からの再送抑止、本番 build・クライアント/生成 HTTP・実 Chrome の desktop/mobile 操作を検証する。中規模の実用例と全体 CLI の一貫化は上記項目に残す。[手順](examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json)
- [x] React / SQLite の作成 API に永続的な操作キーと所有者別の結果照会を追加する。Entity と receipt の同一 transaction、同じ主体/key/input の再送と異なる input の409、rollback 後のキー再利用、別プロセス同時送信と再起動後の ID 保持・hook 非再実行を検証する。Chrome の通信再送を含めて応答を破棄し、GET と pending URL reload による復旧も確認する。[契約](examples/feature-workflow/README.md#durable-submission-keys)
- [x] SQLite の永続操作キーを bearer API と HTML の入口にも展開する。API の任意 header と keyless 互換、HTML のランダムキー付き pending URL・hidden field 一致、再送/GET 復旧と409画面、CSRF・所有者とタブ単位 feedback の分離、queue/flash 障害時の hook 非再実行を確認する。[API](examples/feature-workflow/README.md#bearer-api-submission-keys)・[HTML](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
- [x] 共通の操作受付を PostgreSQL・MariaDB・MySQL に展開する。生成 React アプリの HTTP 経路で別プロセスの同時送信、入力衝突、大小文字を区別する主体/key、rollback、再起動後の照会を実 DB で検証する。[テスト手順](examples/feature-workflow/README.md#running-the-persistence-test-with-a-server-database)
- [x] 操作 receipt の保存時刻と明示的な保持・削除 API を追加する。既存行を保持する nullable migration、期限未満の1〜1000件バッチ、並行削除と新規作成、削除後のキー再利用とレポート/監査行の保持を4種類の DB で確認する。[保持と削除](examples/feature-workflow/README.md#receipt-retention)
- [x] `runIdempotent<T>` と操作別の型付き store/transaction adapter を提供する。class・struct のネイティブ結果、再送・競合・失敗とコミット後エラーを検証し、共通 API へ接続した生成レポートを4種類の DB で確認する。[契約](IDEMPOTENCY.md)

完了条件: 規約に沿った標準アプリで、内部ライブラリの手動配線を繰り返さずに主要機能を使える。
型補完・失敗時の説明・拡張方法を確認し、プリセットごとの一連の操作を継続テストする。

## 後続候補と判断待ち

| 候補 | 判断に必要なこと |
| --- | --- |
| OpenAPI・API クライアント生成 | DTO とルートのメタデータ設計、Kinmokusei のツール連携 |
| デコレーターによるルート登録 | Kinmokusei の callable decorator adapter が利用可能になり、既存の明示登録と共存できること |
| ストリーミング upload | M7 の通常 upload より大きな入力向けの契約、メモリ・一時ファイルの管理 |
| SSE の永続イベント履歴 / WebSocket | SSE は型付きJSON・heartbeat・書き込み期限・切断伝播・再接続IDを提供。永続リプレイと WebSocket は接続所有権と配信保証を検討する |
| メトリクス・トレース | M2 の request ID / ログ契約との接続、外部観測基盤の adapter |

これらは検討候補であり、まだ実装順序や採用方式を確定していない。

## 進捗の更新方法

着手した項目は状態を「進行中」に変更し、対象 API・完了条件・関連する変更へのリンクを記載する。
完了時はチェックを入れ、FEATURES と [tests/TEST_MATRIX.md](tests/TEST_MATRIX.md) を更新する。
テストを用意したことと、実際に実行して成功したことを分けて記録する。
実装順序を変える場合も、未完了の項目と変更理由を残す。
