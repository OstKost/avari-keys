import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("avari-hysteria-cert-reload")


class CertificateReloadTest(unittest.TestCase):
    def test_only_matching_pair_restarts_active_service(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            cert, key = root / "cert.pem", root / "key.pem"
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=example.test", "-days", "1", "-keyout", str(key), "-out", str(cert)], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            tools = root / "bin"
            tools.mkdir()
            marker = root / "restart"
            (tools / "systemctl").write_text('#!/bin/sh\nprintf "%s\\n" "$*" > "$MARKER"\n')
            (tools / "sleep").write_text('#!/bin/sh\nexit 0\n')
            (tools / "systemctl").chmod(0o755)
            (tools / "sleep").chmod(0o755)
            env = dict(os.environ, PATH=f"{tools}:{os.environ['PATH']}", CERT_PATH=str(cert), KEY_PATH=str(key), MARKER=str(marker))
            subprocess.run(["sh", str(SCRIPT)], env=env, check=True)
            self.assertEqual(marker.read_text().strip(), "try-restart hysteria-server.service")
            marker.unlink()
            subprocess.run(["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048", "-out", str(key)], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            result = subprocess.run(["sh", str(SCRIPT)], env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(marker.exists())
            self.assertNotIn(key.read_text(), result.stderr)


if __name__ == "__main__":
    unittest.main()
