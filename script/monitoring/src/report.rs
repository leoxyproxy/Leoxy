//! Job: print the result and write the JSON report.
use crate::checks::{Check, Measurements};
use std::{fs, path::Path};

pub fn print(m: &Measurements, checks: &[Check], cores: f64, ram_mb: f64) {
    println!("\n=== Leoxy CPU / RAM (Rust) ===");
    println!("{} cores | {:.0} MB system RAM", cores as u32, ram_mb);
    println!("idle : cpu {:.2}%  ram {:.1} MB", m.idle_cpu_avg, m.idle_rss);
    println!("load : cpu avg {:.2}% peak {:.2}%  ram avg {:.1} MB peak {:.1} MB",
        m.load_cpu_avg, m.peak_cpu, m.load_rss_avg, m.peak_rss);
    println!("after: ram {:.1} MB   requests: {} ok, {} failed, {:.0} req/s",
        m.final_rss, m.requests_ok, m.requests_err, m.rps);
    for c in checks {
        println!("  [{}] {:<20} {}", if c.pass { "PASS" } else { "FAIL" }, c.name,
            if c.pass && c.name == "proxy_stayed_alive" { "ok" } else { c.detail.as_str() });
    }
}

pub fn write_json(path: &Path, m: &Measurements, passed: bool) {
    let json = format!(
        "{{\"idle_cpu_pct\":{:.3},\"idle_ram_mb\":{:.2},\"load_cpu_avg_pct\":{:.3},\"peak_cpu_pct\":{:.3},\
\"peak_ram_mb\":{:.2},\"final_ram_mb\":{:.2},\"requests_ok\":{},\"requests_failed\":{},\"rps\":{:.1},\"passed\":{}}}\n",
        m.idle_cpu_avg, m.idle_rss, m.load_cpu_avg, m.peak_cpu, m.peak_rss, m.final_rss,
        m.requests_ok, m.requests_err, m.rps, passed
    );
    if let Err(e) = fs::write(path, json) {
        eprintln!("cannot write {}: {e}", path.display());
    }
}
