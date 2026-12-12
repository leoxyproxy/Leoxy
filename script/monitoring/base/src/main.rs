//! Standalone Leoxy CPU/RAM test.
//! Starts a mock upstream + Leoxy, samples idle, applies load, samples again, checks limits.
//! Exit codes: 0 pass, 1 a check failed, 2 setup problem.

mod args;
mod checks;
mod leoxy;
mod load;
mod ports;
mod report;
mod sampler;
mod stats;
mod upstream;

use std::{fs, process::exit, thread, time::{Duration, Instant}};

/// Samples every `interval` for `duration`, pushing into the vectors. False if the process died.
fn sample_for(
    s: &mut sampler::Sampler, duration: Duration, interval: Duration,
    cpu: &mut Vec<f64>, rss: &mut Vec<f64>,
) -> bool {
    let end = Instant::now() + duration;
    while Instant::now() < end {
        thread::sleep(interval);
        match s.sample() {
            Some(x) => { cpu.push(x.cpu_pct); rss.push(x.rss_mb); }
            None => return false,
        }
    }
    true
}

fn main() {
    let a = args::parse();
    let binary = fs::canonicalize(&a.leoxy).unwrap_or_else(|_| {
        eprintln!("leoxy binary not found: {} (run `make build`)", a.leoxy.display());
        exit(2);
    });

    let (up_port, leoxy_port) = (ports::free_port(), ports::free_port());
    upstream::start(up_port);

    let workdir = std::env::temp_dir().join(format!("leoxy-rust-test-{}", std::process::id()));
    leoxy::write_config(&workdir, leoxy_port, up_port);
    let mut child = leoxy::start(&binary, &workdir, leoxy_port);
    if !leoxy::wait_ready(leoxy_port, Duration::from_secs(20)) {
        leoxy::stop(&mut child);
        eprintln!("Leoxy did not answer /ping on port {leoxy_port}");
        exit(2);
    }
    let Some(mut sampler) = sampler::Sampler::new(child.id()) else {
        eprintln!("cannot read process {}", child.id());
        exit(2);
    };
    let interval = Duration::from_millis(a.interval_ms);

    let (mut idle_cpu, mut idle_rss) = (Vec::new(), Vec::new());
    let (mut load_cpu, mut load_rss) = (Vec::new(), Vec::new());
    let (mut cool_cpu, mut cool_rss) = (Vec::new(), Vec::new());

    // 1. idle baseline
    let mut alive = sample_for(&mut sampler, Duration::from_millis(a.idle_ms), interval, &mut idle_cpu, &mut idle_rss);

    // 2. load
    let started = Instant::now();
    let load = load::Load::start(leoxy_port, a.workers);
    if alive {
        alive = sample_for(&mut sampler, Duration::from_secs(a.load_seconds), interval, &mut load_cpu, &mut load_rss);
    }
    let (ok, err) = load.finish();
    let secs = started.elapsed().as_secs_f64();

    // 3. cool-down (is memory released after the load stops?)
    if alive {
        alive = sample_for(&mut sampler, Duration::from_millis(a.cool_ms), interval, &mut cool_cpu, &mut cool_rss);
    }
    leoxy::stop(&mut child);
    let _ = fs::remove_dir_all(&workdir);

    let m = checks::Measurements {
        alive,
        idle_cpu_avg: stats::avg(&idle_cpu),
        idle_rss: stats::avg(&idle_rss),
        load_cpu_avg: stats::avg(&load_cpu),
        peak_cpu: stats::max(&idle_cpu).max(stats::max(&load_cpu)).max(stats::max(&cool_cpu)),
        load_rss_avg: stats::avg(&load_rss),
        peak_rss: stats::max(&idle_rss).max(stats::max(&load_rss)).max(stats::max(&cool_rss)),
        final_rss: cool_rss.last().or(load_rss.last()).copied().unwrap_or(0.0),
        requests_ok: ok,
        requests_err: err,
        rps: ok as f64 / secs,
    };
    let results = checks::evaluate(&m, &a);
    let passed = results.iter().all(|c| c.pass);
    report::print(&m, &results, sampler.cores, sampler.system_ram_mb);
    if let Some(p) = &a.out {
        report::write_json(p, &m, passed);
    }
    exit(if passed { 0 } else { 1 });
}
