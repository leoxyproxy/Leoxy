//! Job: find a free TCP port on localhost.
use std::net::TcpListener;

pub fn free_port() -> u16 {
    let l = TcpListener::bind("127.0.0.1:0").expect("bind to find a free port");
    l.local_addr().unwrap().port()
}
