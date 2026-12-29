import type { Socket } from 'node:net'

/** How long a peer may take nothing of what is still to be sent. */
const STALLED_MS = 30_000
/** How long a peer may keep its half open once everything was sent. */
const LINGER_MS = 1_000
const closing = new WeakSet<Socket>()

/**
 * Send the last bytes and let go of a raw connection.
 *
 * An upgraded connection no longer belongs to the HTTP server: no timeout and
 * no error handler watch it, and ending our half leaves it open until the peer
 * ends its own. A peer that never does would hold it for as long as the server
 * runs. Closing at once is no answer either: bytes the peer is still sending
 * would reset the connection and could cost it our answer. So the rest is read
 * and dropped for a moment, then the connection is closed.
 */
export function closeSocket(socket: Socket, lastBytes = ''): void {
  if (socket.destroyed || closing.has(socket)) return
  closing.add(socket)
  socket.on('error', () => socket.destroy())
  const linger = () => {
    socket.setTimeout(0)
    const timer = setTimeout(() => socket.destroy(), LINGER_MS)
    timer.unref()
    socket.once('close', () => clearTimeout(timer))
  }
  if (socket.writableFinished) {
    linger()
  } else {
    socket.once('finish', linger)
    socket.setTimeout(STALLED_MS, () => socket.destroy())
  }
  if (!socket.writableEnded) socket.end(lastBytes)
  socket.resume()
}
