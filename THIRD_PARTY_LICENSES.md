# Third-party licenses

Kranbelk itself is licensed under [Apache-2.0](LICENSE). Its direct framework
dependencies include Gin and Kinmokusei CLI. The migration CLI invokes a
separately installed `migrate` executable; it is not bundled with Kranbelk.
The GORM adapter is an optional Go module. The framework also pins the
transitive Unicode and HTTP dependencies below to patched releases. Govulncheck is a
development/CI tool downloaded separately and is not bundled with Kranbelk.
Applications may optionally install km-validate for request validation rules;
it is not bundled with Kranbelk.

| Component | Version used | Upstream license |
| --- | --- | --- |
| [gin-gonic/gin](https://github.com/gin-gonic/gin) | v1.12.0 | [MIT](https://github.com/gin-gonic/gin/blob/v1.12.0/LICENSE) |
| [kinmokusei-cli](https://github.com/puffball1567/kinmokusei-cli) | v0.2.0 | Apache-2.0; the module's `LICENSE` contains the same license text as this project's [LICENSE](LICENSE) |
| [km-validate](https://github.com/puffball1567/km-validate) (optional) | v0.3.0 | [Apache-2.0](https://github.com/puffball1567/km-validate/blob/v0.3.0/LICENSE) |
| [golang-migrate/migrate](https://github.com/golang-migrate/migrate) | v4.20.1 | [MIT](https://github.com/golang-migrate/migrate/blob/v4.20.1/LICENSE) |
| [robfig/cron](https://github.com/robfig/cron) (optional calendar scheduler) | v3.0.1 | [MIT](https://github.com/robfig/cron/blob/v3.0.1/LICENSE); notice reproduced in [cron adapter notices](adapters/cron/THIRD_PARTY_LICENSES.txt) |
| [redis/go-redis](https://github.com/redis/go-redis) (optional) | v9.23.0 | [BSD-2-Clause](https://github.com/redis/go-redis/blob/v9.23.0/LICENSE); notice reproduced in [Redis adapter notices](adapters/redis-client/THIRD_PARTY_LICENSES.txt) |
| [gorm.io/gorm](https://github.com/go-gorm/gorm) | v1.31.2 | [MIT](https://github.com/go-gorm/gorm/blob/v1.31.2/LICENSE) |
| [gorm.io/driver/mysql](https://github.com/go-gorm/mysql) | v1.6.0 | [MIT](https://github.com/go-gorm/mysql/blob/v1.6.0/License) |
| [gorm.io/driver/postgres](https://github.com/go-gorm/postgres) | v1.6.3 | [MIT](https://github.com/go-gorm/postgres/blob/v1.6.3/License) |
| [gorm.io/driver/sqlite](https://github.com/go-gorm/sqlite) | v1.6.0 | [MIT](https://github.com/go-gorm/sqlite/blob/v1.6.0/License) |
| [mattn/go-sqlite3](https://github.com/mattn/go-sqlite3) (SQLite dialect dependency) | v1.14.22 | [MIT](https://github.com/mattn/go-sqlite3/blob/v1.14.22/LICENSE) |
| [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) (security floor) | v0.42.0 (framework), v0.41.0 (GORM) | [BSD-3-Clause](https://go.googlesource.com/text/+/refs/tags/v0.42.0/LICENSE) |
| [golang.org/x/net](https://pkg.go.dev/golang.org/x/net) (security floor) | v0.60.0 | [BSD-3-Clause](https://go.googlesource.com/net/+/refs/tags/v0.60.0/LICENSE) |
| [quic-go](https://github.com/quic-go/quic-go) (security floor) | v0.59.1 | [MIT](https://github.com/quic-go/quic-go/blob/v0.59.1/LICENSE) |
| [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) (development/CI only) | v1.9.0 | [BSD-3-Clause](https://go.googlesource.com/vuln/+/refs/tags/v1.9.0/LICENSE) |
| [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) (adapter test driver) | v1.41.0 | [BSD-3-Clause](https://gitlab.com/cznic/sqlite/-/blob/v1.41.0/LICENSE) |

The MIT license files have the same permission and warranty text. Their
individual copyright notices are reproduced below, followed by that text.

gin-gonic/gin:

```text
The MIT License (MIT)

Copyright (c) 2014 Manuel Martínez-Almeida
```

golang-migrate/migrate:

```text
The MIT License (MIT)

Original Work
Copyright (c) 2016 Matthias Kadenbach
https://github.com/mattes/migrate

Modified Work
Copyright (c) 2018 Dale Hui
https://github.com/golang-migrate/migrate
```

gorm.io/gorm:

```text
The MIT License (MIT)

Copyright (c) 2013-present  Jinzhu <wosmvp@gmail.com>
```

gorm.io/driver/mysql, gorm.io/driver/postgres, and gorm.io/driver/sqlite (each):

```text
The MIT License (MIT)

Copyright (c) 2013-NOW  Jinzhu <wosmvp@gmail.com>
```

mattn/go-sqlite3:

```text
The MIT License (MIT)

Copyright (c) 2014 Yasuhiro Matsumoto
```

quic-go:

```text
MIT License

Copyright (c) 2016 the quic-go authors & Google, Inc.
```

MIT permission and warranty text for each component:

```text
Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

modernc.org/sqlite:

```text
Copyright (c) 2017 The Sqlite Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice,
this list of conditions and the following disclaimer in the documentation
and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its contributors
may be used to endorse or promote products derived from this software without
specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND
ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

golang.org/x/text, golang.org/x/net, and govulncheck (each):

```text
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
