//! Job: parse the command line.
use std::{path::PathBuf, process::exit};

pub struct Args {
    pub leoxy: PathBuf,
    pub load_seconds: u64,
    pub workers: usize,
    pub idle_ms: u64,
    pub cool_ms: u64,
    pub interval_ms: u64,
    pub max_cpu: f64,
    pub max_idle_cpu: f64,
    pub max_rss_mb: f64,
    pub max_growth_mb: f64,
    pub min_rps: f64,
    pub out: Option<PathBuf>,
}

fn usage() -> ! {
    eprintln!(
        "usage: leoxy-resource-test --leoxy <path-to-leoxy-binary> [options]\n\
         \x20 --load-seconds 10   --workers 32    --idle-ms 2000   --cool-ms 2000   --interval-ms 250\n\
         \x20 --max-cpu 90        --max-idle-cpu 5  --max-rss-mb 256  --max-growth-mb 64\n\
         \x20 --min-rps 100       --out report.json"
    );
    exit(2);
}

pub fn parse() -> Args {
    let mut a = Args {
        leoxy: PathBuf::new(),
        load_seconds: 10,
        workers: 32,
        idle_ms: 2000,
        cool_ms: 2000,
        interval_ms: 250,
        max_cpu: 90.0,
        max_idle_cpu: 5.0,
        max_rss_mb: 256.0,
        max_growth_mb: 64.0,
        min_rps: 100.0,
        out: None,
    };
    let mut it = std::env::args().skip(1);
    while let Some(flag) = it.next() {
        let val = it.next().unwrap_or_else(|| usage());
        let num = || val.parse::<f64>().unwrap_or_else(|_| usage());
        match flag.as_str() {
            "--leoxy" => a.leoxy = PathBuf::from(&val),
            "--load-seconds" => a.load_seconds = num() as u64,
            "--workers" => a.workers = num() as usize,
            "--idle-ms" => a.idle_ms = num() as u64,
            "--cool-ms" => a.cool_ms = num() as u64,
            "--interval-ms" => a.interval_ms = num() as u64,
            "--max-cpu" => a.max_cpu = num(),
            "--max-idle-cpu" => a.max_idle_cpu = num(),
            "--max-rss-mb" => a.max_rss_mb = num(),
            "--max-growth-mb" => a.max_growth_mb = num(),
            "--min-rps" => a.min_rps = num(),
            "--out" => a.out = Some(PathBuf::from(&val)),
            _ => usage(),
        }
    }
    if a.leoxy.as_os_str().is_empty() {
        usage();
    }
    a
}
