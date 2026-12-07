## Docker Hub Benchmark Results

Performance comparison between the previous and updated Leoxy Docker images.

### Test Configuration

| Setting | Value |
|:---|---:|
| Method | GET |
| Concurrency | 100 |
| Request limit (Health) | 10,000 |
| Duration (MongoDB) | 60 seconds |
| Old Leoxy port | 8080 |
| New Leoxy port | 80 |
| Environment | Docker |
 
### 1. Health API

Endpoint: `/api/health`

| Metric | Old Leoxy | New Leoxy | Improvement |
|:---|---:|---:|---:|
| Throughput | 698.53 req/s | **1,003.45 req/s** | **+43.72%** |
| p50 latency | 149.84ms | **91.65ms** | **38.84% lower** |
| p95 latency | 245.11ms | **178.74ms** | **27.08% lower** |
| p99 latency | 315.75ms | **271.07ms** | **14.15% lower** |
| Max latency | 641.20ms | **500.90ms** | **21.88% lower** |
| Accepted | 10,000 | 10,000 | 100% |

### 2. MongoDB API

Endpoint: `/api/user/all`

| Metric | Old Leoxy | New Leoxy | Improvement |
|:---|---:|---:|---:|
| Throughput | 115.58 req/s | **147.63 req/s** | **+27.73%** |
| p50 latency | 897.70ms | **781.82ms** | **12.91% lower** |
| p95 latency | 1.141s | **1.020s** | **10.59% lower** |
| p99 latency | 2.956s | **1.061s** | **64.11% lower** |
| Max latency | 4.828s | **2.945s** | **39.05% lower** |
| Accepted | 6,936 | 8,859 | All accepted requests returned HTTP 200 |

### 3. Key Improvements

- **1.44× faster** Health API throughput.
- **1.28× faster** MongoDB API throughput.
- Lower latency across all measured percentiles in both workloads.
- Both images processed all accepted requests successfully.
- No rejected requests in either benchmark.

### 4. Observations

The updated Leoxy image demonstrates higher throughput and lower latency in both workloads.

The most significant improvement is in the MongoDB API p99 latency, which decreased by approximately 64%.

### 5. Benchmark Notes

- These results represent Docker Hub images tested locally.
- Old Leoxy was exposed on port `8080`, while New Leoxy was exposed on port `80`.
- Health tests processed 10,000 requests per image.
- MongoDB tests ran for 60 seconds per image.
- Client memory measurements are excluded from server memory comparisons because they represent the benchmark client's memory usage.
- Results are workload-specific. Repeated tests with identical port mappings and rotated execution order are recommended for more controlled comparisons.

**Conclusion:** The updated Leoxy Docker image achieved up to 1.44× higher throughput, with lower latency across both Health and MongoDB workloads.
