"""Create disposable TLS material and non-production credentials for M7 tests."""

import json
import secrets
import subprocess
import sys
from pathlib import Path

root = Path(sys.argv[1])
address = sys.argv[2]
root.mkdir(mode=0o700)


def openssl(*args):
    subprocess.run(
        ["openssl", *args], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL
    )


openssl(
    "req",
    "-x509",
    "-newkey",
    "rsa:2048",
    "-nodes",
    "-days",
    "1",
    "-subj",
    "/CN=M7 Acceptance CA",
    "-addext",
    "basicConstraints=critical,CA:TRUE",
    "-addext",
    "keyUsage=critical,keyCertSign,cRLSign",
    "-addext",
    "subjectKeyIdentifier=hash",
    "-keyout",
    str(root / "ca-key.pem"),
    "-out",
    str(root / "ca.pem"),
)
for name, subject, extensions in [
    (
        "server",
        "m7-auth",
        f"subjectAltName=DNS:m7-auth,IP:{address}\nextendedKeyUsage=serverAuth\n",
    ),
    ("client-1", "m7-client-1", "extendedKeyUsage=clientAuth\n"),
    ("client-2", "m7-client-2", "extendedKeyUsage=clientAuth\n"),
]:
    request, key, certificate, ext = [
        root / (name + suffix) for suffix in (".csr", "-key.pem", ".pem", ".ext")
    ]
    ext.write_text(
        "basicConstraints=critical,CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n"
        + extensions
    )
    openssl(
        "req",
        "-new",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-subj",
        "/CN=" + subject,
        "-keyout",
        str(key),
        "-out",
        str(request),
    )
    openssl(
        "x509",
        "-req",
        "-in",
        str(request),
        "-CA",
        str(root / "ca.pem"),
        "-CAkey",
        str(root / "ca-key.pem"),
        "-CAcreateserial",
        "-CAserial",
        str(root / "ca.srl"),
        "-days",
        "1",
        "-extfile",
        str(ext),
        "-out",
        str(certificate),
    )
config = {
    name: secrets.token_urlsafe(24) for name in ("password", "bearer", "api_key", "client_secret")
}
config.update(username="m7-user", client_id="m7-oauth-client")
(root / "config.json").write_text(json.dumps(config))
