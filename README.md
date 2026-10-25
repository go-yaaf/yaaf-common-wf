# yaaf-common-wf
Go-Yaaf common lightweight workflow library
# GO-YAAF Workflow Engine
![Project status](https://img.shields.io/badge/version-1.2-green.svg)
[![Build](https://github.com/go-yaaf/yaaf-common-postgresql/actions/workflows/build.yml/badge.svg)](https://github.com/go-yaaf/yaaf-common-wf/actions/workflows/build.yml)
[![Coverage Status](https://coveralls.io/repos/go-yaaf/yaaf-common-postgresql/badge.svg?branch=main&service=github)](https://coveralls.io/github/go-yaaf/yaaf-common-wf?branch=main)
[![Go Report Card](https://goreportcard.com/badge/github.com/go-yaaf/yaaf-common-postgresql)](https://goreportcard.com/report/github.com/go-yaaf/yaaf-common-wf)
[![GoDoc](https://godoc.org/github.com/go-yaaf/yaaf-common-postgresql?status.svg)](https://pkg.go.dev/github.com/go-yaaf/yaaf-common-wf)
![License](https://img.shields.io/dub/l/vibe-d.svg)

## Overview
`yaaf-common-wf` is a lightweight workflow engine Go library.


## Features

*   Connect to PostgresSQL database with a simple connection string.
*   Full implementation of `yaaf-common` IDatabase and IDatastore interfaces.
*   CRUD and Bulk operations for entities.
*   A simple query language to query the database.
*   DDL operations to create/drop tables and indexes.
*   Support for Cloud SQL Proxy.
*   Pub/Sub mechanism to publish entity changes.

## Getting Started

### Prerequisites

*   Go 1.25 or higher
*   Postgres SQL database

### Installation

To add the library to your project, run the following command:

```bash
go get -v -t github.com/go-yaaf/yaaf-common-wf
```

### Usage
## Running Tests

The tests are integration tests that require a running Postgres SQL instance (some spin
up a Docker container automatically; others read the connection string from the
`TEST_DB_URI` environment variable and skip when it is not set).

> Do **not** hardcode credentials in test files — always provide them via `TEST_DB_URI`.

```bash
export TEST_DB_URI="postgres://user:password@localhost:5432/test_db"
go test -v ./...
```
