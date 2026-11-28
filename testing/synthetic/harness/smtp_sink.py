"""A local SMTP sink for the tender simulation: every message is saved as .eml.

    python testing/synthetic/harness/smtp_sink.py --port 2525 --dir <folder>

Stdlib only (asyncio). It speaks enough SMTP for SiteWise's sender
(internal/correspondence/send.go, Go's net/smtp): EHLO/HELO, MAIL, RCPT,
DATA, RSET, NOOP, QUIT. It never offers STARTTLS, so the sender goes on in
plain text on loopback; it accepts any AUTH PLAIN or LOGIN if a sender
insists. It listens on 127.0.0.1 only.

Each message is written to <dir>/<n>-<utc stamp>.eml, the envelope in an
`X-Sink-Envelope-*` header block above the message as received, so the
harness reads To from the envelope as well as from the headers.
"""
import argparse
import asyncio
import base64
import sys
import time
from pathlib import Path


class Sink:
    def __init__(self, folder: Path):
        self.folder = folder
        self.folder.mkdir(parents=True, exist_ok=True)
        self.count = len(list(self.folder.glob("*.eml")))

    def save(self, sender: str, rcpts: list, data: bytes) -> Path:
        self.count += 1
        stamp = time.strftime("%Y%m%dT%H%M%S", time.gmtime())
        path = self.folder / f"{self.count:04d}-{stamp}.eml"
        head = (f"X-Sink-Envelope-From: {sender}\r\n"
                f"X-Sink-Envelope-To: {', '.join(rcpts)}\r\n"
                f"X-Sink-Received: {time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}\r\n").encode()
        tmp = path.with_suffix(".part")
        tmp.write_bytes(head + data)
        tmp.replace(path)  # the harness never sees half a message
        return path


def unstuff(lines: list) -> bytes:
    """DATA lines as received, dot-unstuffed (RFC 5321 4.5.2)."""
    out = []
    for line in lines:
        if line.startswith(b".."):
            line = line[1:]
        out.append(line)
    return b"".join(out)


async def session(sink: Sink, reader: asyncio.StreamReader, writer: asyncio.StreamWriter, log):
    def send(line: str):
        writer.write((line + "\r\n").encode())

    send("220 sitewise-harness-sink ESMTP")
    await writer.drain()
    sender, rcpts = "", []
    try:
        while True:
            raw = await reader.readline()
            if not raw:
                break
            line = raw.decode("utf8", "replace").rstrip("\r\n")
            verb = line[:4].upper()
            if verb in ("EHLO",):
                # No STARTTLS, no SIZE limit worth enforcing; AUTH offered so
                # a sender with a user set can still log in.
                writer.write(b"250-sitewise-harness-sink\r\n250-8BITMIME\r\n250-AUTH PLAIN LOGIN\r\n250 SMTPUTF8\r\n")
            elif verb == "HELO":
                send("250 sitewise-harness-sink")
            elif verb == "AUTH":
                parts = line.split()
                mech = parts[1].upper() if len(parts) > 1 else ""
                if mech == "PLAIN" and len(parts) == 2:
                    send("334 ")
                    await writer.drain()
                    await reader.readline()
                elif mech == "LOGIN":
                    for prompt in (b"Username:", b"Password:"):
                        if mech == "LOGIN" and len(parts) == 3 and prompt == b"Username:":
                            continue  # initial response carried the user
                        send("334 " + base64.b64encode(prompt).decode())
                        await writer.drain()
                        await reader.readline()
                send("235 2.7.0 accepted")
            elif verb == "MAIL":
                sender = line.split(":", 1)[1].strip().split()[0].strip("<>") if ":" in line else ""
                rcpts = []
                send("250 2.1.0 ok")
            elif verb == "RCPT":
                rcpts.append(line.split(":", 1)[1].strip().split()[0].strip("<>"))
                send("250 2.1.5 ok")
            elif verb == "DATA":
                if not rcpts:
                    send("503 5.5.1 no recipients")
                    await writer.drain()
                    continue
                send("354 end with <CRLF>.<CRLF>")
                await writer.drain()
                lines = []
                while True:
                    chunk = await reader.readline()
                    if not chunk or chunk in (b".\r\n", b".\n"):
                        break
                    lines.append(chunk)
                path = sink.save(sender, rcpts, unstuff(lines))
                log(f"saved {path.name} to {', '.join(rcpts)}")
                send("250 2.0.0 queued")
                sender, rcpts = "", []
            elif verb == "RSET":
                sender, rcpts = "", []
                send("250 2.0.0 ok")
            elif verb == "NOOP":
                send("250 2.0.0 ok")
            elif verb == "QUIT":
                send("221 2.0.0 bye")
                await writer.drain()
                break
            else:
                send("502 5.5.2 not implemented")
            await writer.drain()
    except (ConnectionError, asyncio.IncompleteReadError):
        pass
    finally:
        writer.close()


async def serve(port: int, folder: Path, log):
    sink = Sink(folder)
    server = await asyncio.start_server(lambda r, w: session(sink, r, w, log), "127.0.0.1", port)
    log(f"SMTP sink on 127.0.0.1:{port}, saving to {folder}")
    async with server:
        await server.serve_forever()


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--port", type=int, default=2525)
    ap.add_argument("--dir", type=Path, required=True)
    args = ap.parse_args(argv)

    def log(msg):
        print(time.strftime("%H:%M:%S"), msg, flush=True)

    try:
        asyncio.run(serve(args.port, args.dir, log))
    except KeyboardInterrupt:
        return 0
    return 0


if __name__ == "__main__":
    sys.exit(main())
