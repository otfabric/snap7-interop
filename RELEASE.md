# snap7-interop Releases

## How a release is made

1. Rename **Unreleased** below to `## vX.Y.Z` (with `**Date:**` and `**Previous release:**`), and set `snap7_interop` in `versions.yaml` to the same version, in one change. `make lint` (and so `make ci` and CI) fails when RELEASE.md has no notes for `snap7_interop`.
2. `make ci` on the commit to release.
3. Run the `Release` workflow on `main` from the Actions tab and pick the bump (`patch` by default, `minor` or `major`) that gives `vX.Y.Z`, or push the tag `vX.Y.Z` yourself. The release workflow checks the notes of the tag first, then runs `make ci`, builds each image on a native amd64 and arm64 runner, scans it, pushes it by digest, joins the two digests into one signed multi-arch manifest list under `vX.Y.Z` and `X.Y.Z`, and creates the GitHub release with `manifest.json` (`scripts/release-manifest.py`), `images.txt`, `versions.yaml`, `THIRD_PARTY_NOTICES.md`, a source SBOM and `SHA256SUMS`.
4. Consumers pin the digests from the release body, `manifest.json` or `images.txt`.

The notes are the body of the GitHub release, followed by the image digests:
everything after the heading `## vX.Y.Z` up to the next line that is exactly
`---` (`scripts/release-notes.sh vX.Y.Z` prints it). This is the format of
every otfabric repository and the rule of the shared release workflow, so:
one section per version, newest first, each ending with a `---` line, and no
`---` line inside a section.

Tags are immutable. A fix is a new version.

---

## v0.9.2

**Date:** 2026-12-24
**Previous release:** v0.9.1

### Summary

The pure-Python reference is python-snap7 3.9.0, and the base images are the current ones. The fixtures, the container contract and the behaviour of both servers on the wire are unchanged.

### Changed

- **python-snap7 3.8.0 to 3.9.0.** Its stock server now writes a single bit instead of the whole byte, refuses an out-of-range write as a whole, and reads the REAL, BIT and DINTEGER data lengths in bytes. The adapter answers Read Var and Write Var in its own handlers, so nothing changes on the wire; what the stock server does is updated in `docs/COMPATIBILITY.md`.
- **Base images.** `debian:bookworm-slim` and `python:3.12-slim-bookworm` are pinned to their current digests.
- **Own image.** The base images of the `otfabric` image are the current ones. It is not part of a release.

---

## v0.9.1

**Date:** 2026-12-14
**Previous release:** v0.9.0

### Summary

Two false passes in the harness of v0.9.0 are fixed, found in review: a waiver for a multi-item step could hide an item failing for another reason, and the probe accepted a block-list answer that was not one, or that left block types out. The images, the fixtures and the container contract are unchanged.

### Fixed

- **Known differences of a multi-item step are matched item by item.** A row matched the outcome of the step's first differing item, so a step answering `success;write-protected;protocol-failure;success` was a known difference although its third item failed. A row now names one item, `<step>.<item>`; the step is a known difference only when each failing item has its row and every other item passes, and never when the job itself failed. A row for a whole step does not cover its items, and `make validate` refuses one. `otfabric multi-item-read-only` is listed as items `0.1` and `0.2`.
- **interop-probe checks the block-list answer.** It took any user data answer: another function group or subfunction, or an answer listing only `DB=3`, and the runner took the types not listed as 0, so `block-list` passed. Now the answer must be ROSCTR 7 with the parameter of a list-blocks answer (group block functions, subfunction list blocks), and list each of the seven block types exactly once (entry `0x30`, no unknown or repeated type, no bytes left over), as both references and the recorded CPUs do; otherwise it is a protocol failure. A type the answer leaves out is never counted as 0.

### Tests

- `scripts/test_report_to_results.py`: listed items, an unlisted failing item, a stale item row, a step row against items, a failed job. `internal/s7client/items_test.go`: 19 block-list answers. `TestRunEndpoint_listBlocksIncomplete`.

---

## v0.9.0

**Date:** 2026-12-14
**Previous release:** v0.8.0

### Summary

Fixture schema 1.1.0 and seven fixtures for what the matrix did not cover: multi-item Read Var and Write Var jobs, word lengths, PDU negotiation, a write filling the PDU and the block list. The python adapter's data lengths of a write now match native Snap7. The container contract is unchanged; the 15 existing fixtures and their compiled form are unchanged.

### Added

- **Fixture schema 1.1.0.** Operations `multi-read`, `multi-write` (`items`, 1 to 20), `negotiate` (`pduSize`, `negotiatedPduSize`) and `list-blocks` (`blockCounts`), and `wordLen` for a read, write or item. A 1.0.0 fixture may not use them (`E_EXPECTATION`). The compiler records each fixture's own schema version. Capability tokens `operation.multi-item`, `operation.word-length`, `operation.pdu-negotiation` and `operation.block-list` (docs/CAPABILITIES.md).
- **Fixtures** `multi-item-read`, `multi-item-write`, `multi-item-read-only`, `word-lengths`, `pdu-negotiation`, `large-write` and `block-list` (docs/FIXTURES.md). They pass on both references; the `otfabric` image has two new known differences (`0x03` for read-only items, no block functions).
- **interop-probe** sends multi-item jobs, typed items, a requested PDU size and the block list. A multi-item step reports every item (`items`) and sums them up in `bytesHex`.
- **docs/COMPATIBILITY.md** records the characterisation behind the fixtures: what the references agree on, and where they differ (PDU sizes below 480, more than 20 items, answers beyond the PDU, odd addressing, SZL, clock, unknown functions). Native Snap7 crashes on a multi-item read of more than about 10 items in ResourceLess mode, which the adapter uses for a read-only area; fixtures with a read-only area stay at 10 items.

### Fixed

- **python adapter, data lengths of a write.** A REAL (`0x07`) data length is in bytes (python-snap7 wrote 1 byte of 4). A write whose data does not fill the item is refused with `0x07` (python-snap7 wrote the partial data). A DINTEGER (`0x06`) length counts bits in both the single- and the multi-item path, as native Snap7 reads it. v0.8.0's notes said DINTEGER lengths were in bytes in the multi-item path: that differed from native Snap7 and is corrected here.

---

## v0.8.0

**Date:** 2026-12-14
**Previous release:** v0.7.4

### Summary

The pure-Python reference moves to python-snap7 3.8.0 (was 3.2.1), and every base image moves to its current digest. Both were found by the Upstream workflow (#8). The upstream delta exposed a gap: a multi-item Read Var or Write Var through the python adapter was answered as a single item. The adapter now answers every item. The policy pin moves to otfabric/engineering 1.11. The container contract, the fixtures and their expected results are unchanged.

### Changed

- **python-snap7 3.8.0.** The adapter uses no API that 3.3 to 3.8 renamed or removed. All 15 canonical fixtures expect the same results. The adapter replaces upstream's single-item read and write handling, so these upstream changes do not reach a fixture:
  - read-only areas (3.6.0, item `0x03`): the adapter keeps `0x0A`, as native Snap7 answers (docs/COMPATIBILITY.md);
  - `None` for a read without an address (3.5.0);
  - the multi-item parsing (3.3.1), which the fix below needed.
- **Multi-item Read Var and Write Var through the python adapter.** 3.2.1 parsed only the first item and answered one item: 4 bytes of DB1 for a read, or only the first item written. 3.8.0 parses every item, and the adapter's single-item override then answered `0x05` with one item and wrote nothing.
  - The adapter now decodes each item from the raw parameters and answers it with the single-item rules: a bit item by its bit number, `0x05` out of range, `0x0A` for a missing or read-only area, and `0x07` for a write item whose data is missing. Every item but the last is padded to even length. Items are applied one by one, as native Snap7 does.
  - The lengths of DINTEGER (`0x06`), REAL and OCTET STRING data are in bytes, as Wireshark and go-s7comm read them. python-snap7 3.8.0's own multi-item write reads the DINTEGER length as bits.
  - Tests: `adapters/python/tests/test_multi_item.py`, five items each way, plus missing data. On python-snap7 3.8.0 the previous adapter fails them.
  - No fixture covers a multi-item job: fixture schema v1 has one item per expectation.
- **Base images.** New digests, verified with `docker buildx imagetools inspect`: `debian:bookworm-slim@sha256:e67eeead736f…` (native builder and runtime), `python:3.12-slim-bookworm@sha256:44cf1793efa7…`, and for `own/go-s7comm` `golang:1.27.4-trixie@sha256:026581175181…` and `debian:trixie-slim@sha256:8aa5a7bf5a19…`. Native Snap7 stays at `f6ff90317ca5`, the HEAD of SCADACS/snap7.
- **`own/go-s7comm` requires go-s7comm v0.27.0** (was v0.26.0), and with it go-cotp v1.4.4. In v0.27.0 the server reports refusals at the bound of the handshakes from two goroutines, one for the facts and one for the log lines (policy 1.11, OBS-R03). The adapter sets no `Logger` and no observer, so it answers as before. The image itself is published by the **Own stack (go-s7comm)** workflow, outside this release.
- **Policy 1.11.** `.otfabric/policy.yaml`, AGENTS.md, and the `otfabric-policy` of policy.yml (v1.11.2). Policies 1.10 and 1.11 ask nothing new of the `interoperability` profile.

---

## v0.7.4

**Date:** 2026-12-05
**Previous release:** v0.7.3

### Summary

`own/go-s7comm` requires go-s7comm v0.26.0 (was v0.25.0), which fixes GHSA-683g-rqf7-2h4g. The reference images (native Snap7, python-snap7), their pins, the container contract and the fixtures are unchanged.

### Changed

- `own/go-s7comm` requires go-s7comm v0.26.0; go-cotp v1.4.2 and go-tpkt v1.2.2 are unchanged. go-s7comm v0.26.0 gives the connections in their handshake, and the closing of refused connections, bounds the server owns whatever the listener's connections do in `RemoteAddr` or `Close`, queues refused connections up to a bound and pauses `Accept` at it (`AcceptPauses`), and reports nothing once `Close` has returned (`ObservationsAfterClose`); this is the fix of GHSA-683g-rqf7-2h4g (affected: v0.10.0 to v0.25.0). The adapter serves a TCP listener of its own and sets only `MaxPDUSize`: no `Logger`, hook or decision, and TCP connections close promptly, so the `otfabric` image registers and serves the fixture's areas and answers as before. The image itself is published by the **Own stack (go-s7comm)** workflow from the latest go-s7comm release, outside this release.

### Correction to v0.7.3

v0.7.3 said that go-s7comm v0.24.1 fixed GHSA-5fh9-xc3q-2gg6 and that v0.25.0 was past it. That fix was incomplete: GHSA-683g-rqf7-2h4g (affected: go-s7comm v0.10.0 to v0.25.0) is fixed in go-s7comm v0.26.0, which this release requires. Like GHSA-5fh9-xc3q-2gg6, it concerns listeners whose connections block, panic or end their goroutine in `RemoteAddr` or `Close`, which the adapter's TCP listener does not.

---

## v0.7.3

**Date:** 2026-12-05
**Previous release:** v0.7.2

### Summary

`own/go-s7comm` requires go-s7comm v0.25.0 (was v0.19.0), past GHSA-5fh9-xc3q-2gg6 (fixed in go-s7comm v0.24.1). The reference images (native Snap7, python-snap7), their pins, the container contract and the fixtures are unchanged.

### Changed

- `own/go-s7comm` requires go-s7comm v0.25.0; go-cotp v1.4.2 and go-tpkt v1.2.2 are unchanged. Between v0.19.0 and v0.25.0 go-s7comm's `server` bounds the connections in their COTP handshake, overall and per source (v0.20.0 to v0.22.0), counts and abandons application code at `Close` (v0.23.0, v0.24.0), calls no method of an accepted connection on the accept loop (v0.24.1, GHSA-5fh9-xc3q-2gg6), and bounds `Close` by `Config.CloseTimeout`, 5 s by default (v0.25.0). The adapter serves a TCP listener of its own (`net.ListenConfig`) and sets only `MaxPDUSize`: no `Logger`, hook or decision, and TCP connections close promptly, so the `otfabric` image registers and serves the fixture's areas and answers as before. GHSA-5fh9-xc3q-2gg6 concerns listeners whose connections block, panic or end their goroutine in `RemoteAddr` or `Close`, which a TCP listener does not. The image itself is published by the **Own stack (go-s7comm)** workflow from the latest go-s7comm release, outside this release.

---

## v0.7.2

**Date:** 2026-12-04
**Previous release:** v0.7.1

### Summary

The harness module moves to Go 1.26, the organisation's minimum. The reference images (native Snap7, python-snap7), their pins, the container contract and the fixtures are unchanged.

### Changed

- `go.mod` declares `go 1.26.0` (was 1.25.0). Consumers that run the self-tests of this release with `go-version-file` get Go 1.26.
- CI tests Go 1.26 only (was 1.25 and 1.26), the CI, release and upstream workflows set up Go 1.26.x, and `versions.yaml` records tooling Go 1.26. `own/go-s7comm` already declared go 1.26.

---

## v0.7.1

**Date:** 2026-11-30
**Previous release:** v0.7.0

### Summary

`own/go-s7comm` requires go-s7comm v0.19.0 (was v0.17.1). The reference images (native Snap7, python-snap7), their pins, the container contract and the fixtures are unchanged.

### Changed

- `own/go-s7comm` requires go-s7comm v0.19.0; go-cotp v1.4.2 and go-tpkt v1.2.2 are unchanged. Between v0.17.1 and v0.19.0 go-s7comm's `server` gained `CheckRead` and `OnWrite` hooks (v0.18.0) and an admission decision, connection and request facts and hook refusals (v0.19.0); its client addresses timers and counters by element (v0.18.0). The adapter sets none of the new `server.Config` fields, so the `otfabric` image registers and serves the fixture's areas and answers as before. That image is published by the **Own stack (go-s7comm)** workflow from the latest go-s7comm release, outside this release.

---

## v0.7.0

**Date:** 2026-11-15
**Previous release:** v0.6.1

### Summary

The release publishes `manifest.json`, and `versions.yaml` records every reference with the fields `results.json` and the manifest take from it. OT Fabric's own image is scanned before it is pushed. Images, the container contract and the fixtures are unchanged.

### Added

- **`manifest.json`** in the GitHub release, written by `scripts/release-manifest.py`: the release version and commit, the contract and fixture schema versions, the platforms, and per published reference its image by digest and its upstream (name, repository, version, revision, licence, roles). The release fails without a digest for every reference that `versions.yaml` marks `published: true`. `images.txt` stays.
- `versions.yaml`: `native_snap7` gains `name`, `version` (`f6ff90317ca5`, the short revision: the SCADACS fork has no releases), `roles` and `published`; `python_snap7` gains `repository`, `license`, `roles` and `published`. `scripts/check-versions.sh` also checks that the Snap7 version is the short revision of the Dockerfile's, and that a reference is `published: true` exactly when `PUBLISHED_ADAPTERS` of the Makefile and `images:` name it.

### Changed

- `scripts/report-to-results.py` takes the name, repository, version, revision and licence of the references from `versions.yaml` (`scripts/references.py`) instead of constants, and refuses an entry without them. `results.json` is unchanged except that python-snap7 now has its `upstream`.
- The **Own stack (go-s7comm)** workflow scans `snap7-interop-otfabric` with the release gate (Trivy, fixable CRITICAL and HIGH) before it pushes it. SECURITY.md says that this image is scanned like the release images and that it has a floating `:latest`, which a rebuild replaces.
- `own/go-s7comm` requires go-cotp v1.4.2 and go-tpkt v1.2.2 (fewer allocations per segment and packet; nothing changes on the wire or in the API). The image is published by hand, outside this release.
- CONTRIBUTING.md, *When CI runs*: what the release workflow runs.

### Documentation

- `docs/COMPATIBILITY.md`, *Write to a read-only area*, and the README: a real CPU 1214C DC/DC/DC (S7-1200, firmware V4.2) answers a write to a write-protected DB with item code `0x03` and no header error. The capture was posted on [python-snap7#976](https://github.com/gijzelaerr/python-snap7/issues/976#issuecomment-6800464989) and is kept in go-s7comm's `testdata/captures`. The `otfabric` image's `0x03` is the code this CPU sends. An S7-300 or S7-1500 is still open (#19).

---

## v0.6.1

**Date:** 2026-11-06
**Previous release:** v0.6.0

### Summary

The read-only write difference of the otfabric image (item code `0x03` where both references send `0x0A`) is reclassified as an intentional semantic difference and documented against the Siemens codes. Images, the container contract and the fixtures are unchanged.

### Changed

- `tests/known-bugs.tsv` is now `tests/known-differences.tsv`, the name the other `*-interop` harnesses use for classified differences of a pin. Its one entry gives the Siemens STEP 7 V20 *Use of FETCH/WRITE* page as evidence and says why the references send `0x0A`. `scripts/interop.sh`, `scripts/validate-fixtures.py` and the otfabric self-test read the new name; the waiver in `results.json` is unchanged.

### Documentation

- `docs/COMPATIBILITY.md`, section *Write to a read-only area*: the codes `0x03`, `0x05` and `0x0A` in Siemens, Wireshark, PLC4X, python-snap7 and Snap7; why Snap7 sends `0x0A`; that `0x0A` also means "range limit exceeded"; and that header-level refusals (`0x81/0x04`, `0x85`, `0x83/0x04` on an S7-300) are a different case from per-item write protection.
- `README.md`, `docs/CAPABILITIES.md`, `docs/CONTAINER_CONTRACT.md`, `docs/FIXTURES.md` and `own/go-s7comm/README.md` link to it. The README's open item is now the real-CPU capture (#19), not "only if Snap7 can emit `0x03`".

### Open

- Real-CPU evidence and the clarification questions to python-snap7, Snap7 (SCADACS) and Apache PLC4X: #19.

---

## v0.6.0

**Date:** 2026-11-06
**Previous release:** v0.5.0

### Summary

The repository layout of every otfabric `*-interop` harness (`engineering/docs/own-stack-rollout.md`). Image names, the container contract and the fixtures are unchanged.

### Changed

- `servers/` is now `adapters/` (`adapters/native`, `adapters/python`); `docs/compatibility.md` is `docs/COMPATIBILITY.md`.
- `scripts/lib.sh`, `scripts/smoke.sh <adapter>` and `scripts/interop.sh <adapter-a> <adapter-b>` replace `scripts/interop-run.sh` and the Makefile's `_smoke-run`. `image_of` takes `ADAPTER_IMAGE_<adapter>`, and `VERSION=vX.Y.Z` tests the images of a release. The smoke test now also checks that a missing fixture is refused before readiness, that `server_ready` is logged, and that SIGTERM stops the server with exit code 0.
- The results writer takes each server's adapter and image. The references' independence comes from `versions.yaml`, and any other image's from what it reports (`version`). A failing step listed in `tests/known-bugs.tsv` is a `known-difference` with a waiver; an entry that no longer reproduces fails the run.
- The otfabric self-test uses these scripts; `own/go-s7comm/selftest.sh`, `verdict.py` and `known-differences.tsv` are gone. Its one known difference (read-only write, `0x03` against `0x0A`) is in `tests/known-bugs.tsv`.

### Added

- `tests/cases.tsv` (the fixtures `scripts/interop.sh` runs) and `tests/known-bugs.tsv`, checked against the fixtures by `scripts/validate-fixtures.py`.
- `scripts/check-versions.sh`: the pins of the Dockerfiles and `requirements.txt` against `versions.yaml`. Also `scripts/retry.sh`.
- Makefile: `ADAPTERS`, `PUBLISHED_ADAPTERS`, `all`, `validate`, `documents`, `smoke`, `capabilities` (`interop-probe capabilities`), `print-adapters`, `print-published-adapters`, `buildx-setup`, `buildx`, `publish-arch`, `publish-manifest`, `digests`, `clean`. The old target names still work.
- `REQUIREMENTS.md` (R1 isolation, with `own/` as the one exception), `docs/FIXTURES.md` (the fixture catalog, moved from README), `docs/CAPABILITIES.md` (the capability matrix, moved from COMPATIBILITY, with otfabric), `licenses/` (LGPL-3.0 and GPL-3.0 texts for Snap7), `.dockerignore`, and the `policy.yml` workflow.

### Breaking changes

- None for consumers. A local script or CI job that calls `scripts/interop-run.sh` or paths under `servers/` must use `scripts/interop.sh native python` and `adapters/`.

---

## v0.5.0

**Date:** 2026-11-06
**Previous release:** v0.4.2

### Summary

- **Our own stack behind the contract** (ADR-0012 in otfabric/engineering): `own/go-s7comm/` builds `ghcr.io/otfabric/snap7-interop-otfabric`, the go-s7comm `server` package behind the container contract, adapter name `otfabric`. It is not an independent implementation and not part of this release: the manual workflow **Own stack (go-s7comm)** builds it from the latest go-s7comm release, runs the smoke test and every fixture against the reference images of the latest harness release (`own/go-s7comm/selftest.sh`), and publishes `:<go-s7comm version>` and `:latest` from `main`. Known difference: it answers a write to a read-only area with `0x03` where the references send `0x0A` (`own/go-s7comm/known-differences.tsv`).
- **Contract 1.1**: adds the otfabric image, its `version` command and `independentEngine: false` in what it reports. The references are unchanged.
- **CI**: checks that nothing outside `own/go-s7comm/` depends on go-s7comm.

- **Go 1.25**: `golang.org/x/text` moves to v0.41.0 (govulncheck), which requires it; `versions.yaml` and CI follow.
- **CI and release run on native runners**: each architecture builds on its own GitHub runner (`ubuntu-latest` for amd64, `ubuntu-24.04-arm` for arm64) in parallel, with no QEMU emulation. CI now also smoke-tests, scans and runs interop on arm64. The release pushes each image and architecture by digest, then joins them into one signed multi-arch manifest list under the release tags. Both architectures are scanned for fixable CRITICAL and HIGH findings before anything is tagged.
- **Release notes come from RELEASE.md**, as in every otfabric repository: the section of the tag, up to its `---` line, is the body of the GitHub release, followed by the image digests and pin snippets. `scripts/release-notes.sh` extracts it; `make lint`, CI and the release workflow fail when the notes of the version are missing.
- **Harness fixes**: `interop-probe` applies `--timeout` per request, as documented, rather than once to the whole session. A step after a failed reconnect reports a transport failure instead of panicking. `junit.xml` counts an `invalid` fixture as a failure. `fixturectl` rejects a JSON number of exactly 2^63 (int64) or 2^64 (uint64); use the string form. `fixturectl` reports an overlap for a `bool` patch of a bit already set, or over a one-byte `uint8` patch or initializer, unless it has `replace: true`; only different bits of one byte may share it.

### Breaking changes

- None.

---

## v0.4.2

**Date:** 2026-11-01
**Previous release:** v0.4.1

### Changed

- Policy 1.2: build output in `bin/` and `release/`, and shared CI at v3.3.0.

---

## v0.4.1

**Date:** 2026-10-31
**Previous release:** v0.4.0

### Changed

- Policy 1.2: build output in `bin/` and `release/`, and shared CI at v3.3.0.

---

## v0.4.0

**Date:** 2026-10-30

**Previous release:** v0.3.0

## Summary

Interop results as the organisation's interop-result-v1.

## Changes

### Added

- **`reports/results.json`** ([interop-result-v1](schemas/interop-result-v1.schema.json)): `make interop` derives it from the fixture reports, one result per fixture with the ID `fixture.<fixture-id>`. Only `pass` counts as passing; a run with no pass fails. Existing reports keep their shape.

---

## v0.3.0

**Date:** 2026-10-19
**Previous release:** v0.2.0

## Summary

The project's artifacts now carry its name, snap7-interop. The servers, the
fixtures and the interop results are unchanged.

### Breaking changes

- **Images**: published as `ghcr.io/otfabric/snap7-interop-native` and
  `ghcr.io/otfabric/snap7-interop-python`. v0.2.0 and earlier stay available
  under the old `snap-interop-native` and `snap-interop-python` names; no new
  tags are pushed there.
- **Go module**: `github.com/otfabric/snap7-interop` (was
  `github.com/otfabric/snap-interop`). The module only holds internal packages
  and tooling, so no importer is affected.
- **Server binaries and package**: `snap7-interop-native`, `snap7-interop-python`,
  and the Python package `snap7_interop_server` (distribution
  `snap7-interop-server`). Both images keep their entrypoints, so `docker run`
  invocations need only the new image name.
- **versions.yaml**: the version key is `snap7_interop` (was `snap_interop`).

### Unchanged

- The container contract: the `SNAP_INTEROP_*` environment variables, the
  `/run/snap-interop` state directory, ports, log events and exit codes.
- The compiled fixture format string `snap-interop-compiled-fixture` and the
  fixture contents, so vendored fixtures in consumers stay valid.

## Pins

| Component | Version / pin |
| --- | --- |
| `snap7_interop` | `0.3.0` |
| Fixture schema | `1.0.0` |
| Fixture compiler | `0.1.0` |
| Native Snap7 | `f6ff90317ca5d54250f4dcd29209689a74e26d82` |
| `python-snap7` | `3.2.1` |
| Tooling | Go 1.23, Python 3.12 |

## Pull

```bash
docker pull ghcr.io/otfabric/snap7-interop-native:v0.3.0
docker pull ghcr.io/otfabric/snap7-interop-python:v0.3.0
```

---

## v0.2.0

**Date:** 2026-10-19
**Previous release:** v0.1.0

## Summary

Dependency and security refresh. The fixtures, the container contract and the
interop results are unchanged.

- **Pure-Python server**: `python-snap7` bumped from `3.0.0` to `3.2.1`. The adapter's `_read_from_memory_area` override now returns the item return code with the data, as 3.2 expects. All 15 canonical fixtures give the same results as on `3.0.0`.
- **Image security**: both runtime images apply Debian security updates at build time, which clears the fixable critical `perl-base` CVEs (CVE-2026-13221, CVE-2026-42496, CVE-2026-8376) the image scan reported. The Python image no longer ships `pip`, whose vendored `urllib3`, `msgpack` and `setuptools` carried fixable high CVEs; the server never installs packages at runtime.
- **Docs**: the project is named snap7-interop throughout, and go-s7comm links point at its `main` branch.

## Pins

| Component | Version / pin |
| --- | --- |
| `snap_interop` | `0.2.0` |
| Fixture schema | `1.0.0` |
| Fixture compiler | `0.1.0` |
| Native Snap7 | `f6ff90317ca5d54250f4dcd29209689a74e26d82` |
| `python-snap7` | `3.2.1` |
| Tooling | Go 1.23, Python 3.12 |

## Pull

```bash
docker pull ghcr.io/otfabric/snap-interop-native:v0.2.0
docker pull ghcr.io/otfabric/snap-interop-python:v0.2.0
```

Prefer digest pins downstream (`docker buildx imagetools inspect …`).

## Breaking changes

- None.

---

## v0.1.0

**Date:** 2026-07-17
**Previous release:** none

## Summary

First public release of fixture-driven dual Snap7 interoperability servers for
black-box S7 client testing. Both adapters consume the same compiled fixtures;
equivalence is gated by `make interop`. Images publish to GHCR for
`linux/amd64` and `linux/arm64` with immutable tags (no floating `latest`).

- **Native server**: Snap7 ResourceLess adapter (`ghcr.io/otfabric/snap-interop-native`), pinned SCADACS/snap7 revision, in-tree `aarch64_linux.mk` for arm64.
- **Pure-Python server**: `python-snap7==3.0.0` `InteropServer` adapter (`ghcr.io/otfabric/snap-interop-python`) with no `libsnap7`; OOR / bit / RO surface aligned to native.
- **Fixture toolchain**: Draft 2020-12 schema, semantic validation, canonical compiler (`fixturectl`), golden `fixtures/compiled/`, and invalid fixtures with stable diagnostics.
- **Canonical matrix (15)**: `basic-db`, `write-cycle`, `multiple-dbs`, `markers-io`, `typed-values`, `integer-boundaries`, `floating-point`, `bit-access`, `unaligned-range`, `last-valid-byte`, `out-of-range`, `read-only-reject`, `large-read`, `concurrent-reads`, `reconnect-state`.
- **Interop runner**: Black-box probe + reports under `reports/<fixture-id>/` (`report.json`, `report.md`, `junit.xml`).
- **Container contract**: `SNAP_INTEROP_*` env, `server_ready` readiness, health check, SIGTERM, atomic state snapshot, read-only rootfs + `cap_drop ALL` + `NET_BIND_SERVICE`.
- **Release hardening**: Digest-pinned base images, `THIRD_PARTY_NOTICES.md`, SBOM (`make sbom`), Trivy scan gates (`make scan` / release workflow), tag-triggered GHCR publish with provenance artifacts.
- **Docs**: README scope/catalog/TODOs, `docs/compatibility.md`, `docs/go-s7comm-coverage.md`, ADRs, `SECURITY.md`.

## Pins

| Component | Version / pin |
| --- | --- |
| `snap_interop` | `0.1.0` |
| Fixture schema | `1.0.0` |
| Fixture compiler | `0.1.0` |
| Native Snap7 | `f6ff90317ca5d54250f4dcd29209689a74e26d82` |
| `python-snap7` | `3.0.0` |
| Tooling | Go 1.23, Python 3.12 |

## Pull

```bash
docker pull ghcr.io/otfabric/snap-interop-native:v0.1.0
docker pull ghcr.io/otfabric/snap-interop-python:v0.1.0
```

Prefer digest pins downstream (`docker buildx imagetools inspect …`).

## Breaking changes

- None (initial release).

## Known limitations

- Read-only write rejects normalize to `address-out-of-range` (Snap7 item `0x0A`), not a distinct `write-protected` (`0x03`) — see [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) (then `docs/compatibility.md`).
- Timers / counters, Identify / SZL / CPU state / diagnostics, and block upload/download are deferred.
- Optimized S7-1200/1500 DB addressing is out of v1 scope.
- Test infrastructure only — do not expose to untrusted networks.

---
