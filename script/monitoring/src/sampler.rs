//! Job: read CPU and RAM of one process.
use std::thread;
use sysinfo::{Pid, System};

const MB: f64 = 1024.0 * 1024.0;

pub struct Sampler {
    sys: System,
    pid: Pid,
    pub cores: f64,
    pub system_ram_mb: f64,
}

pub struct Sample {
    pub cpu_pct: f64, // % of the WHOLE machine (sysinfo is per core, so we divide)
    pub rss_mb: f64,
}

impl Sampler {
    pub fn new(pid: u32) -> Option<Sampler> {
        let mut sys = System::new();
        sys.refresh_memory();
        let pid = Pid::from_u32(pid);
        if !sys.refresh_process(pid) {
            return None;
        }
        Some(Sampler {
            cores: thread::available_parallelism().map(|n| n.get()).unwrap_or(1) as f64,
            system_ram_mb: sys.total_memory() as f64 / MB,
            sys,
            pid,
        })
    }

    /// None means the process is gone.
    pub fn sample(&mut self) -> Option<Sample> {
        if !self.sys.refresh_process(self.pid) {
            return None;
        }
        let p = self.sys.process(self.pid)?;
        Some(Sample { cpu_pct: p.cpu_usage() as f64 / self.cores, rss_mb: p.memory() as f64 / MB })
    }
}
