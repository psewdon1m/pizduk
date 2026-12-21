"""Pseudo-terminal fixture for installed Pizduk command tests."""

import fcntl
import os
import pty
import select
import signal
import struct
import termios
import time

UP, DOWN, ENTER, ESC = b"\x1b[A", b"\x1b[B", b"\r", b"\x1b"


class Terminal:
    def __init__(self, binary, args, env, exit_code=0):
        self.exit_code = exit_code
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 26, 92, 0, 0))
            os.execve(binary, [binary, *args], env)
        self.output = b""

    def __enter__(self):
        return self

    def __exit__(self, exc_type, *_):
        try:
            deadline = time.monotonic() + 2
            while time.monotonic() < deadline:
                pid, status = os.waitpid(self.pid, os.WNOHANG)
                if pid:
                    if exc_type is None:
                        assert os.WIFEXITED(status) and os.WEXITSTATUS(status) == self.exit_code, status
                    return
                time.sleep(0.05)
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
            if exc_type is None:
                raise AssertionError("TUI did not exit")
        finally:
            os.close(self.fd)

    def expect(self, *texts):
        targets = [text.encode() for text in texts]
        deadline = time.monotonic() + 10
        while any(target not in self.output for target in targets):
            if time.monotonic() >= deadline:
                missing = [text for text, target in zip(texts, targets) if target not in self.output]
                raise AssertionError(f"Missing {missing!r} in {self.output[-4000:]!r}")
            if select.select([self.fd], [], [], 0.15)[0]:
                self.output += os.read(self.fd, 8192)
        end = max(self.output.index(target) + len(target) for target in targets)
        seen, self.output = self.output[:end], self.output[end:]
        return seen

    def key(self, keys, count=1):
        for _ in range(count):
            os.write(self.fd, keys)
            time.sleep(0.14)
