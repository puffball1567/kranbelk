# Kranbelk の目標と設計方針

更新日: 2026-10-21。
実装状況は [FEATURES.md](FEATURES.md)、実装順序は [ROADMAP.md](ROADMAP.md) を参照。

## 目指すフレームワーク

Kranbelk は、Symfony のような重厚なフルスタック Web フレームワークを、
Laravel くらい直感的な使い心地で提供することを目指す。
これは機能の幅と開発体験の目標であり、両者の API や内部実装をそのまま移植する計画ではない。
Kinmokusei の型、Result、コントローラーのメソッド値、Go との相互運用に合う設計にする。

現在の HTTP・CLI 基盤は、この目標に向けた最初の層。
最終的には API、サーバー側で HTML を返すアプリ、React 等を組み合わせるアプリを、
共通の設定・サービス・認証・永続化・テスト・運用の仕組みで構築できるようにする。

## 構造と使い心地

| 軸 | 設計方針 | 利用者から見える結果 |
| --- | --- | --- |
| 機能の厚み | HTTP、アプリケーション kernel、DI、設定、永続化、画面、認証、非同期処理を統合する | Web アプリの主要な作業をフレームワーク内の一貫した手順で進められる |
| コンポーネント構成 | 汎用処理は独立ライブラリにし、adapter と service provider で接続する | 必要な領域だけ利用でき、実装を交換できる |
| 規約と既定構成 | 標準のディレクトリ構成、名前、設定、生成テンプレートを用意する | 最初の画面や CRUD のために各ライブラリを一つずつ配線しなくてよい |
| 明示的な拡張 | 既定値の上書き、constructor 注入、provider 登録、ネイティブ API を提供する | 規約から外れる要件にも対応できる |
| 型とエラー | 型付き設定・DTO・サービスと Result の契約を揃える | 補完しやすく、失敗を起動時または明確な境界で検出できる |
| CLI | 生成、開発起動、テスト、DB 操作、ジョブ実行などの導線を統合する | 日常の開発作業を覚えやすいコマンドで行える |
| 診断 | 開発時のエラー画面・profiler と、本番向けの安全な応答・ログを分ける | 原因を追いやすく、本番では内部情報を露出しない |

「交換可能」と「すぐ使える」を両立するため、標準 adapter と設定済みプリセットを提供する。
標準構成が選ぶ実装と、その変更方法を文書化する。
ORM は 2026-10-18 に GORM を既定にする方針を確定した。既定構成への組み込みと
Kinmokusei の class Entity とのマッピングは未実装で、既存 adapter は任意導入のまま。
DB を使わないアプリには依存を要求せず、直接 SQL と adapter の交換口を維持する。
既定 DB と queue backend 等の採用先はまだ決定していない。

## アプリケーションの層と設計の自由度

Entity はデータの項目と型を定義した専用オブジェクトとし、業務ロジックを持つことは必須にしない。
Repository はテーブルに対する検索・保存をまとめ、標準 CRUD とアプリ固有の検索を提供する。
アプリ側の Service は業務処理を実装する。Mail・Queue・Storage 等のフレームワーク標準サービスは、
設定・DI・交換可能な backend adapter・テスト用 fake を通じて利用できる構成を目指す。
標準サービスの利用 API と backend の採用・実装状況は区別し、SQS 等の候補を実装済みとは扱わない。

Controller の分割単位や Service / UseCase の層構成はフレームワークで固定しない。
複数の操作を持つ Controller とシングルアクション Controller のどちらも選べる余地を保つ。
リソースごとの Service を複数束ねる UseCase をアプリが追加する構成も選べるようにするが、
UseCase 層やリソースと Service の一対一対応を標準アプリの必須規約にはしない。
当面は専用の Action / UseCase 実行基盤を追加せず、通常のクラス・メソッドと明示的な DI を使って
利用者が構成を選べる設計とする。継承する基底クラスや特定のクラス名・ディレクトリ名を
ルート登録や transaction の成立条件にせず、transaction 境界は業務処理をまとめる呼び出し側で選べるようにする。

これは設計方針であり、将来の API・生成テンプレートでこの自由度を維持する。
現在の DI とライフサイクルの契約は [SERVICES.md](SERVICES.md) を参照。

## Service scope の指定方針

2026-10-19 に、高レベルのサービス登録は同じ `scope` 項目で指定する方針を確定した。
登録モードは `Scope.DEFAULT`・`Scope.REQUEST`・`Scope.TRANSIENT`・`Scope.INSTANCE` とする。
作成済みオブジェクトも `Scope.INSTANCE` として同じ項目で選べるようにする。

- `DEFAULT`: 同じ登録・コンテナ内でインスタンスを共有する singleton。
- `REQUEST`: request の実行スコープ内で共有する。job 等への適用は明示的な実行スコープで扱う。
- `TRANSIENT`: 注入先ごとに独立したインスタンスを生成する。注入後のメソッド呼び出しごとに作り直す意味にはしない。
- `INSTANCE`: 呼び出し側が作成済みのオブジェクトを登録し、同じオブジェクトを返す。

寿命と生成方法の概念上の違いは維持しつつ、利用者が指定する登録モードを `scope` に統一する。
`INSTANCE` は値を受け取り、他の scope は生成定義を受け取る。値と生成定義の矛盾した指定は拒否する。
2026-10-21 に `Container.register()` と `ServiceRegistration<T>` で実装した。
既存の `singleton()` / `scoped()` API も維持する。自動 constructor 検出は未実装。
詳しい契約は [SERVICES.md](SERVICES.md#unified-scope-registration) を参照。

## Transaction の管理方針

2026-10-18 に、自動管理を標準とし、必要な場合は手動管理を選べる方針を確定した。

- 自動管理では、コールバックの成功で commit、`Result` の失敗・外へ抜ける例外・キャンセルでは rollback する。panic でも後始末を行い、元の panic を伝播する。
- 自動管理の利用者には commit / rollback の呼び出しや、commit を `return` する独自規約を要求しない。コールバックの戻り値は通常の成功・失敗の契約として扱う。
- 手動管理は別 API とし、開始後に commit / rollback を明示する。手動の commit は呼び出した時点で確定し、コールバック終了まで確定を遅らせる意味にはしない。
- 手動管理でも、未完了で処理範囲を抜けた場合の rollback を保証する。確定・取消を忘れた正常終了は未完了エラーとし、完了後の transaction の再利用は拒否する。
- commit 失敗の結果を成功として扱わず、後始末の失敗で元のエラーや例外を隠さない。イベント・ジョブの commit 後配信は、実際の commit 成功を確認してから行う。

通常のデータ操作では、注入された Repository が同じ実行スコープの transaction に参加し、
利用者が操作ごとに database から Repository を取り直したり、native transaction を渡したりしない構成を目指す。
GORM と直接 SQL の接続境界は内部にまとめ、公開する高レベル API は Kinmokusei で完結させる。
自動管理と transaction への自動参加は別の機能として実装・検証する。

DB 対応プリセットの `Database` と注入された Entity Repository で実装した。
request / job ごとの実行スコープを使い、入れ子・重複開始は拒否する。
同一スコープの並行処理はコールバック終了までに待ち合わせる。
既存の明示的な native SQL / GORM API との区別と契約は [DATABASE.md](DATABASE.md#transaction-management-policy-planned) を参照。

## 到達する機能領域

以下は目標の範囲。実装済みかどうかは FEATURES の一覧で判断する。

| 領域 | 到達目標 |
| --- | --- |
| kernel・DI | service provider、依存解決、scope、起動・終了 hook、環境別の構成 |
| HTTP・ルーティング | 名前付きルート、URL 生成、コントローラー、ミドルウェア、ポリシー、リクエスト・レスポンスの一貫した API |
| 設定・ログ | 型付き設定、環境別設定、構造化ログ、request ID、health / readiness |
| データ | DB 接続、query builder / ORM 連携、repository、transaction、migration、seed、テスト用データ |
| ビュー・フォーム | レイアウトと部品を持つ HTML テンプレート、エスケープ、入力検証、エラー表示、入力値の復元 |
| 認証・認可 | session / cookie と API 認証、ログイン・ログアウト、認可ルール、CSRF、拡張可能な主体・保存先 |
| 状態・ファイル | session、flash message、cache、ファイル保存・upload、交換可能な store |
| イベント・非同期 | イベントと listener、ジョブ・queue、retry / 失敗管理、定期実行、終了処理 |
| ユーザーへの通知 | メール、通知 channel、テンプレート、テスト時の fake |
| 国際化 | locale、翻訳、複数形、フォーム・検証メッセージとの連携 |
| 開発体験 | 統合 CLI、watch、生成、profiler、機能テスト、認証・DB・ジョブ等のテスト helper |
| フロントエンド連携 | サーバー側 HTML と React プリセット、asset build / 配信、API 接続、開発時の同時起動 |

## 日常の開発で満たしたいこと

- 生成直後のプロジェクトが動き、設定箇所と次に編集するファイルが分かる。
- コントローラーから設定・サービス・DB・ビューを自然に利用でき、同じ依存解決の規約が通用する。
- 入力エラーは API では JSON、画面ではフォームのエラーと入力復元として扱える。
- ログイン、認可、保存、ジョブ投入、メール送信を、標準の実例から組み合わせられる。
- 日常の CRUD は少ない記述で書け、複雑な業務ロジックは型付きサービスに分離できる。
- テストでは認証状態、DB、メール、queue、時間などを制御でき、外部の実サービスを必須にしない。

便利な API の背後でも、依存の所有者、scope、transaction、キャンセル、エラーの挙動は説明可能にする。
グローバルな隠れた状態に依存する設計や、型の情報を失う万能なアクセス API は避ける。

## 既存ドキュメントとの関係

[README の Design direction](README.md#design-direction) にある
「Kranbelk がアプリケーション体験を担う」「Gin が HTTP エンジンを担う」
「汎用機能は独立ライブラリにする」という方針を維持し、フルスタックの到達目標を具体化した。

`kinmokusei-cli` は既に CLI で使用している。`km-validate` は validation issue の連携に対応している。
`kinmokusei-env` と `kinmokusei-log` は生成アプリの設定・ログ adapter で再利用している。
独立ライブラリが存在することと、Kranbelk への統合が完了していることは区別する。
