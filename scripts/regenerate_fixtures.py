#!/usr/bin/env python3
"""Regenerate errcode and validate fixtures with the repository's generators."""
from pathlib import Path
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(prefix="gkit-protoc-") as directory:
    binaries = Path(directory)
    generators = [("go", root, "google.golang.org/protobuf/cmd/protoc-gen-go"), ("go-errcode", root/"cmd/protoc-gen-go-errcode", "."), ("go-validate", root/"cmd/protoc-gen-go-validate", "."), ("go-gorm", root/"cmd/protoc-gen-go-gorm", ".")]
    for name, module, package in generators:
        subprocess.run(["go", "build", "-mod=readonly", "-o", str(binaries/("protoc-gen-"+name)), package], cwd=module, check=True)
    tests = root/"cmd/protoc-gen-go-errcode/tests"
    subprocess.run(["protoc", f"--plugin=protoc-gen-go={binaries/'protoc-gen-go'}", f"--plugin=protoc-gen-go-errcode={binaries/'protoc-gen-go-errcode'}", "--go_out=paths=source_relative:.", "--go-errcode_out=paths=source_relative:.", "-I.", "-I..", "test.proto"], cwd=tests, check=True)
    tests = root/"cmd/protoc-gen-go-validate/tests"
    files = sorted(str(p.relative_to(tests)) for p in (tests/"cases").rglob("*.proto"))
    subprocess.run(["protoc", f"--plugin=protoc-gen-go-validate={binaries/'protoc-gen-go-validate'}", "--go-validate_out=paths=source_relative:.", "-I.", "-I..", *files], cwd=tests, check=True)

    tests = root/"cmd/protoc-gen-go-gorm/tests/user"
    subprocess.run(["protoc", f"--plugin=protoc-gen-go-gorm={binaries/'protoc-gen-go-gorm'}", "--go-gorm_out=paths=source_relative:.", "-I.", "-I../..", "user.proto"], cwd=tests, check=True)
