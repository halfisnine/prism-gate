#!/usr/bin/env python3
"""Publish the verified CI artifact; never rebuild it or deploy a service."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import urllib.request


REPOSITORY = "halfisnine/prism-gate"
IMAGE = "vidbin/prism-gate"


def publication(event, ref, requested, sha, repository):
    if repository != REPOSITORY or event not in {"push", "workflow_dispatch"}:
        return None
    if event == "workflow_dispatch" and not requested:
        return None
    if not re.fullmatch(r"[0-9a-f]{40}", sha):
        raise ValueError("Invalid source commit")
    if ref == "refs/heads/main":
        return {"tag": "sha-" + sha, "latest": True, "sha_tag": False}
    if event == "push" and ref.startswith("refs/tags/v"):
        version = ref.removeprefix("refs/tags/")
        if len(version) > 128 or not re.fullmatch(r"v\d+\.\d+\.\d+(?:-[a-zA-Z0-9][a-zA-Z0-9.-]*)?", version):
            raise ValueError("Release tag must be vMAJOR.MINOR.PATCH, with optional prerelease")
        return {"tag": version, "latest": False, "sha_tag": True}
    if event == "workflow_dispatch" and ref.startswith("refs/heads/codex/"):
        return {"tag": "candidate-" + sha, "latest": False, "sha_tag": False}
    return None


def verify_artifact(root, sha):
    allowed = {"build/dev/prismgate", "build/dev/prismgate-image.tar"}
    seen = set()
    for line in (root / "build/dev/SHA256SUMS").read_text().splitlines():
        digest, name = line.split(maxsplit=1)
        if name not in allowed or name in seen or not re.fullmatch(r"[0-9a-f]{64}", digest):
            raise ValueError("Unexpected checksum entry")
        with (root / name).open("rb") as stream:
            if hashlib.file_digest(stream, "sha256").hexdigest() != digest:
                raise ValueError("Artifact checksum mismatch: " + name)
        seen.add(name)
    if seen != allowed:
        raise ValueError("Candidate binary or image checksum missing")
    manifest = json.loads((root / "docs/evidence/artifacts/pg015/build-manifest.json").read_text())
    if manifest.get("source_commit") != sha:
        raise ValueError("Artifact source commit mismatch")
    return manifest


def main_is_current(sha):
    headers = {"Accept": "application/vnd.github+json", "User-Agent": "PrismGate-publisher"}
    if os.environ.get("GITHUB_TOKEN"):
        headers["Authorization"] = "Bearer " + os.environ["GITHUB_TOKEN"]
    request = urllib.request.Request("https://api.github.com/repos/" + REPOSITORY + "/git/ref/heads/main", headers=headers)
    with urllib.request.urlopen(request, timeout=20) as response:
        return json.load(response)["object"]["sha"] == sha


def publish(root, sha, plan, username, token):
    if not username or not token:
        raise ValueError("Configure DOCKERHUB_USERNAME and DOCKERHUB_TOKEN in this repository's Actions secrets")
    manifest = verify_artifact(root, sha)
    with tempfile.TemporaryDirectory(prefix="prismgate-docker-auth-") as auth:
        environment = {k: v for k, v in os.environ.items() if k not in {"DOCKERHUB_TOKEN", "DOCKERHUB_USERNAME", "GITHUB_TOKEN"}}
        environment["DOCKER_CONFIG"] = auth

        def docker(*args, stdin=None):
            result = subprocess.run(["docker", *args], input=stdin, text=True, capture_output=True, env=environment)
            if result.returncode:
                raise RuntimeError(result.stderr.replace(token, "[redacted]")[-2000:])
            return result.stdout

        local = "prismgate:ci-" + sha
        docker("load", "-i", str(root / "build/dev/prismgate-image.tar"))
        inspected = json.loads(docker("image", "inspect", local))[0]
        labels = inspected["Config"].get("Labels", {})
        if inspected["Id"] != manifest["image_id"] or labels.get("org.opencontainers.image.revision") != sha:
            raise ValueError("Loaded image does not match verified candidate")
        if (inspected["Os"], inspected["Architecture"]) != ("linux", "amd64"):
            raise ValueError("Candidate platform must be linux/amd64")
        docker("login", "docker.io", "--username", username, "--password-stdin", stdin=token)
        tags = [plan["tag"]]
        if plan["sha_tag"]:
            tags.append("sha-" + sha)
        for tag in tags:
            destination = IMAGE + ":" + tag
            docker("tag", local, destination)
            docker("push", destination)
        # Serialize this job in Actions and avoid an older run moving latest
        # backwards after a newer main commit has already been published.
        if plan["latest"] and main_is_current(sha):
            docker("tag", local, IMAGE + ":latest")
            docker("push", IMAGE + ":latest")
            tags.append("latest")
        elif plan["latest"]:
            print("A newer main commit exists; published the commit tag without updating latest.")
        raw = docker("buildx", "imagetools", "inspect", IMAGE + ":" + plan["tag"], "--format", "{{json .Manifest}}")
        digest = json.loads(raw)["digest"]
        if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
            raise ValueError("Invalid registry manifest digest")
        return {"image": IMAGE, "tags": tags, "digest": digest, "source_commit": sha, "production_deployed": False}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--candidate", type=Path, required=True)
    args = parser.parse_args()
    sha = os.environ["GITHUB_SHA"]
    plan = publication(os.environ["GITHUB_EVENT_NAME"], os.environ["GITHUB_REF"], os.environ.get("INPUT_PUBLISH") == "true", sha, os.environ["GITHUB_REPOSITORY"])
    if plan is None:
        print("This event does not publish images.")
        return
    result = publish(args.candidate.resolve(), sha, plan, os.environ.get("DOCKERHUB_USERNAME", ""), os.environ.get("DOCKERHUB_TOKEN", ""))
    Path("dockerhub-publication.json").write_text(json.dumps(result, indent=2) + "\n")
    summary = "### Docker Hub image published\n\n"
    summary += "\n".join("- `" + IMAGE + ":" + tag + "`" for tag in result["tags"])
    summary += "\n\nExact image: `" + IMAGE + "@" + result["digest"] + "`\n\nSource: `" + sha + "`\n"
    if os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as stream:
            stream.write(summary)
    print(summary)


if __name__ == "__main__":
    main()
