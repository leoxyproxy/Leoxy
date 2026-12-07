## Benchmark Results

Comparing the previous and updated Leoxy implementations.

**Test Configuration**
- Method: GET
- Concurrency: 100
- Request limit: 5,000 requests per test
- Health API: No database
- MongoDB API: Database-backed endpoint
- All requests completed successfully (100% accepted).

### 1. Health API (No Database)

Endpoint: `/api/health`

| Metric | Old Leoxy | New Leoxy |
|:---|---:|---:|
| Throughput (req/s) | 887.18 | **1,381.94** |
| p50 | 99.39ms | **65.93ms** |
| p95 | 241.99ms | **124.71ms** |
| p99 | 294.29ms | **203.66ms** |
| Max latency | 424.66ms | **251.76ms** |
| Accepted | 5,000 | 5,000 |
| Rejected | 0 | 0 |

### 2. MongoDB API

Endpoint: `/api/user/all`

| Metric | Old Leoxy | New Leoxy |
|:---|---:|---:|
| Throughput (req/s) | **149.71** | 149.63 |
| p50 | **752.15ms** | 774.08ms |
| p95 | 1.025s | **1.015s** |
| p99 | 1.077s | **1.051s** |
| Max latency | 1.165s | **1.105s** |
| Accepted | 5,000 | 5,000 |
| Rejected | 0 | 0 |

### 3. Client Memory

Measurements represent benchmark client memory, not proxy server memory.

| API | Metric | Old Leoxy | New Leoxy |
|:---|:---|---:|---:|
| Health | Heap in use | 4.76 MiB | 4.75 MiB |
| Health | Total allocated | 25.11 MiB | 25.16 MiB |
| Health | Malloc allocations | 339,798 | 340,048 |
| MongoDB | Heap in use | 4.56 MiB | 4.66 MiB |
| MongoDB | Total allocated | 25.16 MiB | 25.19 MiB |
| MongoDB | Malloc allocations | 340,146 | 340,320 |

### 4. Performance Improvements

Compared to Old Leoxy:

- **55.77% higher throughput** on the Health API.
- **33.7% lower median latency** on the Health API.
- **48.5% lower p95 latency** on the Health API.
- Nearly identical MongoDB throughput.
- Slightly better p95, p99, and maximum latency on the MongoDB workload.

### 5. Observations

- New Leoxy delivers a significant improvement in the Health API benchmark.
- The database-backed workload remains practically identical in throughput.
- Both implementations successfully processed all 5,000 requests.
- Client-side memory allocation remains nearly identical.

**Note:** Results are workload-specific. Multiple runs with rotated execution order are recommended to reduce measurement bias.
