// This file defines a bounded pool of reusable proxy copy buffers.
package proxy

const (
	// bufferSize matches the chunks copied by the reverse proxy's response writer.
	bufferSize     = 32 * 1024
	// bufferPoolSize bounds retained memory when many proxy responses complete together.
	bufferPoolSize = 64
)

// bufferPool holds a bounded channel of reusable fixed-size byte slices.
type bufferPool struct {
	// buffers bounds retained slices and lets Get/Put remain nonblocking.
	buffers chan []byte
}

// newBufferPool creates an empty pool with capacity for size buffers.
func newBufferPool(size int) *bufferPool {
	return &bufferPool{buffers: make(chan []byte, size)}
}

// Get reuses a buffer when available and allocates one when the pool is empty.
func (p *bufferPool) Get() []byte {
	select {
	case buffer := <-p.buffers:
		return buffer
	default:
		return make([]byte, bufferSize)
	}
}

// Put retains only correctly sized buffers and drops them when the pool is full.
func (p *bufferPool) Put(buffer []byte) {
	if cap(buffer) != bufferSize {
		return
	}
	select {
	case p.buffers <- buffer[:bufferSize]:
	default:
	}
}

// sharedBufferPool is shared by reverse proxies to reduce response-copy allocations.
var sharedBufferPool = newBufferPool(bufferPoolSize)
