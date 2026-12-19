# Embedded baseline

Apple M1 Pro, 8 CPU cores, 16 GiB, macOS 26.6.2, Go 1.27.5 arm64. Single-machine engineering measurements, ordinary background load. Timings include timer and scheduling costs. No paid model, remote service or live server was involved.

```sh
OLONGHON_MEASURE=1 go test -count=1 -run TestMeasurements -v ./embedded
go build -o /tmp/measure-helper ./examples/shurongo-investigation/helper
python3 examples/shurongo-investigation/measure.py /tmp/measure-helper
```

| Operation | Samples | p50 µs | p95 µs | p99 µs | per second |
|---|---:|---:|---:|---:|---:|
| In-process simulation | 20,000 | 0.167 | 0.167 | 0.209 | 4,868,894 |
| Project, mask, validate | 10,000 | 0.917 | 1.458 | 3.167 | 852,025 |
| Full synthetic read | 10,000 | 2.000 | 2.792 | 6.292 | 416,256 |
| Full read, eight callers | 10,000 | 4.417 | 115.334 | 243.917 | 306,481 |
| Flush 512 events | 100 | 9,822 | 13,475 | 21,827 | 100 |
| Memory-only New and Close | 1,000 | 1.417 | 1.875 | 6.458 | 542,054 |
| Cancel to blocked reader exit | 200 | 1.000 | 2.875 | 7.042 | — |
| Revoke to blocked reader exit | 200 | 1.167 | 2.542 | 4.250 | — |
| Python → helper check | 5,000 | 20.17 | 46.54 | 74.96 | 41,297 |
| Warm helper launch | 100 | 4,167 | 5,373 | 5,798 | — |
| Python launch + SQLite read | 100 | 94,823 | 111,074 | 128,392 | 10.24 |

The policy test matches one grant and target. Full reads project a two-row fixture down to one row. Timing excludes network I/O. SQLite timings include Python startup, opening the read-only database, negative controls and teardown. The helper used 5,664 KiB idle RSS and approximately 60% of one CPU during continuous checks, measured by child resource usage including startup and exit. The retained snapshot occupied 75,310 bytes for 512 events. New reads update memory until explicit checkpoint or shutdown.

**Startup miss.** First launch after a fresh build measured 641 ms, above the 500 ms goal. An earlier first launch took 605 ms. These are individual observations, not a controlled filesystem cache experiment. Warm p95, policy p95, local check p95 and idle memory met their targets. Eight callers showed contention. No latency claim applies to a packaged Shurongo build.

The Go example completed 100 reads with one simulated host approval, zero additional prompts and 2,100 returned data bytes. Client UI prompts were outside this measurement.
