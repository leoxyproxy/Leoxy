//! Job: generate HTTP load against Leoxy with plain TCP keep-alive connections.
use std::{
    io::{BufRead, BufReader, Read, Write},
    net::TcpStream,
    sync::{
        atomic::{AtomicBool, AtomicU64, Ordering},
        Arc,
    },
    thread::{self, JoinHandle},
    time::Duration,
};

pub struct Load {
    stop: Arc<AtomicBool>,
    pub ok: Arc<AtomicU64>,
    pub err: Arc<AtomicU64>,
    handles: Vec<JoinHandle<()>>,
}

/// Sends one GET and reads the whole response. Ok(true) = HTTP 200.
fn one_request(stream: &mut TcpStream, reader: &mut BufReader<TcpStream>) -> std::io::Result<bool> {
    stream.write_all(b"GET /load HTTP/1.1\r\nHost: x\r\n\r\n")?;
    let mut status = String::new();
    reader.read_line(&mut status)?;
    let is_200 = status.contains(" 200 ");
    let mut content_len = 0usize;
    loop {
        let mut line = String::new();
        if reader.read_line(&mut line)? == 0 {
            return Err(std::io::ErrorKind::UnexpectedEof.into());
        }
        if line == "\r\n" || line == "\n" {
            break;
        }
        if let Some(v) = line.to_ascii_lowercase().strip_prefix("content-length:") {
            content_len = v.trim().parse().unwrap_or(0);
        }
    }
    let mut body = vec![0u8; content_len];
    reader.read_exact(&mut body)?;
    Ok(is_200)
}

fn worker(port: u16, stop: Arc<AtomicBool>, ok: Arc<AtomicU64>, err: Arc<AtomicU64>) {
    while !stop.load(Ordering::Relaxed) {
        let Ok(mut stream) = TcpStream::connect(("127.0.0.1", port)) else {
            err.fetch_add(1, Ordering::Relaxed);
            thread::sleep(Duration::from_millis(50));
            continue;
        };
        let _ = stream.set_nodelay(true);
        let _ = stream.set_read_timeout(Some(Duration::from_secs(5)));
        let mut reader = BufReader::new(stream.try_clone().expect("clone stream"));
        while !stop.load(Ordering::Relaxed) {
            match one_request(&mut stream, &mut reader) {
                Ok(true) => { ok.fetch_add(1, Ordering::Relaxed); }
                Ok(false) | Err(_) => {
                    err.fetch_add(1, Ordering::Relaxed);
                    break; // reconnect
                }
            }
        }
    }
}

impl Load {
    pub fn start(port: u16, workers: usize) -> Load {
        let stop = Arc::new(AtomicBool::new(false));
        let ok = Arc::new(AtomicU64::new(0));
        let err = Arc::new(AtomicU64::new(0));
        let handles = (0..workers)
            .map(|_| {
                let (s, o, e) = (stop.clone(), ok.clone(), err.clone());
                thread::spawn(move || worker(port, s, o, e))
            })
            .collect();
        Load { stop, ok, err, handles }
    }

    /// Stops the workers and returns (ok, errors).
    pub fn finish(self) -> (u64, u64) {
        self.stop.store(true, Ordering::Relaxed);
        for h in self.handles {
            let _ = h.join();
        }
        (self.ok.load(Ordering::Relaxed), self.err.load(Ordering::Relaxed))
    }
}
