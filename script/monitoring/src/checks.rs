//! Job: turn measurements into PASS/FAIL checks.
use crate::args::Args;

pub struct Measurements {
    pub alive: bool,
    pub idle_cpu_avg: f64,
    pub idle_rss: f64,
    pub load_cpu_avg: f64,
    pub peak_cpu: f64,
    pub load_rss_avg: f64,
    pub peak_rss: f64,
    pub final_rss: f64,
    pub requests_ok: u64,
    pub requests_err: u64,
    pub rps: f64,
}

pub struct Check {
    pub name: &'static str,
    pub pass: bool,
    pub detail: String,
}

fn check(name: &'static str, pass: bool, detail: String) -> Check {
    Check { name, pass, detail }
}

pub fn evaluate(m: &Measurements, a: &Args) -> Vec<Check> {
    let growth = m.final_rss - m.idle_rss;
    let total = (m.requests_ok + m.requests_err).max(1) as f64;
    let err_pct = 100.0 * m.requests_err as f64 / total;
    vec![
        check("proxy_stayed_alive", m.alive, "Leoxy exited during the test".into()),
        check("idle_cpu", m.idle_cpu_avg <= a.max_idle_cpu,
            format!("{:.2}% avg while idle (limit {:.1}%)", m.idle_cpu_avg, a.max_idle_cpu)),
        check("peak_cpu", m.peak_cpu <= a.max_cpu,
            format!("{:.2}% peak under load (limit {:.1}%)", m.peak_cpu, a.max_cpu)),
        check("peak_ram", m.peak_rss <= a.max_rss_mb,
            format!("{:.1} MB peak (limit {:.0} MB)", m.peak_rss, a.max_rss_mb)),
        check("ram_growth", growth <= a.max_growth_mb,
            format!("{:+.1} MB after load vs idle (limit +{:.0} MB)", growth, a.max_growth_mb)),
        check("throughput", m.rps >= a.min_rps,
            format!("{:.0} req/s (minimum {:.0})", m.rps, a.min_rps)),
        check("request_errors", err_pct <= 1.0,
            format!("{:.2}% failed (limit 1%)", err_pct)),
    ]
}
