//! Job: write the Leoxy config, start the Leoxy process, wait until it answers, stop it.
use std::{
    fs,
    io::{Read, Write},
    net::TcpStream,
    path::{Path, PathBuf},
    process::{Child, Command, Stdio},
    thread,
    time::{Duration, Instant},
};

pub fn write_config(dir: &Path, listen_port: u16, upstream_port: u16) -> PathBuf {
    let cfg_dir = dir.join("leoxy");
    fs::create_dir_all(&cfg_dir).expect("create config dir");
    let yaml = format!(
        "server:\n  port: \"{listen_port}\"\n  security:\n    global_rate_limit: 1000000\n    global_rate_burst: 100000\n\n\
         upstream:\n  - name: \"Frontend\"\n    path: /\n    server_url: \"http://127.0.0.1:{upstream_port}\"\n    security:\n      rate_limit: 1000000\n      rate_limit_burst: 100000\n"
    );
    fs::write(cfg_dir.join("leoxy_config.yaml"), yaml).expect("write config");
    cfg_dir
}

pub fn start(binary: &Path, workdir: &Path, port: u16) -> Child {
    Command::new(binary)
        .current_dir(workdir)
        .env("PORT", port.to_string())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .unwrap_or_else(|e| panic!("cannot start {}: {e}", binary.display()))
}

/// True once GET /ping answers with an HTTP status line.
pub fn wait_ready(port: u16, timeout: Duration) -> bool {
    let end = Instant::now() + timeout;
    while Instant::now() < end {
        if let Ok(mut s) = TcpStream::connect(("127.0.0.1", port)) {
            let _ = s.set_read_timeout(Some(Duration::from_secs(2)));
            if s.write_all(b"GET /ping HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n").is_ok() {
                let mut buf = [0u8; 16];
                if s.read(&mut buf).unwrap_or(0) >= 12 && buf.starts_with(b"HTTP/1.") {
                    return true;
                }
            }
        }
        thread::sleep(Duration::from_millis(200));
    }
    false
}

pub fn stop(child: &mut Child) {
    let _ = child.kill();
    let _ = child.wait();
}
