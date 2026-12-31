#!/usr/bin/env python3
"""Render synthetic preflight inputs and Docker copy archives."""

import base64
import copy
import json
import os
import pathlib
import sys
import tarfile
import uuid


def render(root, image, network, mode, *exact_ids):
    ids = {key: str(uuid.uuid4()) for key in (
        "application_id", "configuration_id", "reservation_id", "log_source_id"
    )}
    if exact_ids:
        if len(exact_ids) != len(ids):
            raise ValueError("Expected all four runtime identifiers")
        ids = {key: str(uuid.UUID(value)) for key, value in zip(ids, exact_ids)}
    (root / "ids").write_text("\n".join(ids.values()) + "\n")
    encode = lambda key: base64.b64encode(key).decode("ascii")
    scope = dict(application_id=ids["application_id"], environment="staging")
    # RFC 8032 test vector: the Go encoding concatenates the seed and public key.
    signing = bytes.fromhex(
        "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60"
        "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"
    )
    certs = root / "certs"
    account = json.loads((certs / "service-account.json").read_bytes())
    worker = dict(
        mode="delivery_only", log_source_id=ids["log_source_id"],
        database_url="postgres://fixture_worker:worker_only@postgres:5432/postgres"
                     "?sslmode=verify-full&sslrootcert=/etc/hello/postgres-ca.crt",
        cluster_identity="MkU3OEVBNTcwNTJENDM2Qk", topic_name="notification.delivery.updated",
        topic_incarnation="preflight-fixture", partition_count=1, retry_min_ms=100, retry_max_ms=1000,
        kafka=dict(brokers=["kafka:9096"], authentication="MTLS", sasl_username="", sasl_password="",
                   ca_pem=(certs / "ca.crt").read_text(),
                   client_certificate_pem=(certs / "client.crt").read_text(),
                   client_key_pem=(certs / "client.key").read_text()),
        delivery=dict(
            **scope, project_id=account["project_id"], credential_project_id=account["project_id"],
            service_account_email=account["client_email"], cross_project_approved=False,
            service_account_file="/etc/hello/fcm/service-account.json",
            routes=[dict(namespace="mobile", key="android", platform="ANDROID",
                         address_type="FCM_REGISTRATION_TOKEN")],
            lease_seconds=60, renew_seconds=15, request_timeout_seconds=10, retry_floor_seconds=10,
            max_attempts=3, receipt_key_id="fixture-key", observation_window_seconds=7200,
            replica_count=1, requests_per_second=1, project_requests_per_second=1, concurrency=1,
            breaker_threshold=5, breaker_cooldown_seconds=15, poll_interval_ms=250, page_size=20,
            database_pool=dict(max_connections_per_replica=2, deployment_connection_budget=2),
            current_key_version=1, fingerprint_key=encode(bytes([1]) * 32),
            encryption_keys=[dict(version=1, key=encode(bytes([2]) * 32))],
            signing_keys=[dict(id="fixture-key", key=encode(signing))],
        ),
    )
    policy = dict(version=1, environment="staging", revision=1, delivery_image=image,
                  network=network, max_applications=1, max_overlap=1, max_database_connections=4,
                  delivery=dict(memory_bytes=134217728, nano_cpus=500000000, pids_limit=64,
                                max_database_connections=2))
    policies = {"worker.json": worker, "policy.json": policy}
    if mode == "--preflight-services":
        send_source_id = str(uuid.uuid4())
        (root / "send-source-id").write_text(send_source_id + "\n")
        shared = dict(
            log_source_id=send_source_id, cluster_identity=worker["cluster_identity"],
            topic_name="notification.send.requested", topic_incarnation=worker["topic_incarnation"],
            partition_count=1, retry_min_ms=100, retry_max_ms=1000, kafka=worker["kafka"],
        )

        def database_url(role):
            return (f"postgres://fixture_{role}:{role}_only@postgres:5432/postgres"
                    "?sslmode=verify-full&sslrootcert=/etc/hello/postgres-ca.crt")

        policies["scheduler.json"] = dict(
            **shared, database_url=database_url("scheduler"), poll_interval_ms=250, page_size=20,
        )
        policies["admission.json"] = dict(
            **shared, database_url=database_url("admission"), mode="admission_only", group_id=network,
        )
        staff = {"issuer": "preflight-fixture"}
        for index, purpose in enumerate(("access", "refresh"), start=7):
            key = base64.urlsafe_b64encode(bytes([index]) * 32).decode().rstrip("=")
            staff[purpose] = dict(audience=f"fixture-{purpose}", active_kid=purpose,
                                 keys=[dict(kid=purpose, key=key)])
        policies["server.json"] = dict(
            database_url=database_url("server"), api_key="fixture-api-key-not-for-deployment",
            staff_tokens=staff, mobile_policy_file="/etc/hello/mobile.json",
            onboarding=dict(fingerprint_key=encode(bytes(range(32))), fingerprint_key_version=1,
                            provisioner_url="https://localhost:8081/",
                            profiles=[dict(id="50000000-0000-4000-8000-000000000001", name="Fixture mobile",
                                           platforms=[dict(platform="ANDROID",application_identifiers=["invalid.fixture.onboarding"])])],
                            ca_pem=(certs / "ca.crt").read_text(),
                            client_certificate_pem=(certs / "onboarding-client.crt").read_text(),
                            client_private_key_pem=(certs / "onboarding-client.key").read_text()),
            ingress=dict(endpoint=dict(listen="127.0.0.1:8080", client_ca_pem=(certs / "ca.crt").read_text(),
                                      server_certificate_pem=(certs / "server.crt").read_text(),
                                      server_key_pem=(certs / "server.key").read_text()),
                         gateway_ips=["127.0.0.1"], ip_per_minute=120, auth_ip_per_minute=8,
                         auth_total_per_minute=60, concurrent_requests=4),
        )
        policies["bootstrap-server.json"] = dict(policies["server.json"], mobile_policy_file="")
        policies["provisioner.json"] = dict(
            listen_address="127.0.0.1:8081", credential_root="/var/lib/hello/credentials",
            database_url=database_url("provisioner"), ingress_identity="spiffe://hello/local/server",
            ca_pem=(certs / "ca.crt").read_text(),
            server_certificate_pem=(certs / "provisioner.crt").read_text(),
            server_private_key_pem=(certs / "provisioner.key").read_text(),
        )
        policies["mobile.json"] = dict(
            current_key_version=1, fingerprint_key=encode(bytes([1]) * 32),
            encryption_keys=[dict(version=1, key=encode(bytes([2]) * 32))],
            projects=[dict(app_id=ids["application_id"], issuer="fixture-identity", audience="fixture-mobile",
                           purpose="mobile", namespace="fixture-users",
                           receipts=dict(environment="staging", verification_keys=[dict(id="fixture-key", key=encode(signing[32:]))],
                                         trusted_tls_proxies=["127.0.0.1"], ip_per_minute=10,
                                         principal_per_minute=10, installation_per_minute=10), verification_key="7UkoxijRwsbq6QM4kFmVYSlZJzpcY/k2NsFGFKyHN9E=",
                           origin_issuer="fixture-origin", origin_audience="fixture-installation", origin_key="ypOsFwUYcHHWe4PH/w7+gQjo7EUwV113JoeTM9vavnw=",
                           routes=[dict(platform="ANDROID", address_type="FCM_REGISTRATION_TOKEN",
                                        provider_namespace="mobile", provider_route_key="android")])],
        )
        candidate_worker = copy.deepcopy(worker)
        candidate_worker["database_url"] = database_url("worker_candidate")
        routes = candidate_worker["delivery"]["routes"]
        if os.environ.get("HELLO_TEST_LEGACY_HANDOFF") != "1":
            routes.append(dict(routes[0], key="ios", platform="IOS"))
        policies["worker-candidate.json"] = candidate_worker
        candidate_mobile = copy.deepcopy(policies["mobile.json"])
        routes = candidate_mobile["projects"][0]["routes"]
        routes.append(dict(routes[0], provider_route_key="ios", platform="IOS"))
        policies["mobile-candidate.json"] = candidate_mobile
    for name, value in policies.items():
        (root / name).write_text(json.dumps(value, separators=(",", ":")) + "\n")


def archive(root, entries):
    with tarfile.open(fileobj=sys.stdout.buffer, mode="w|") as tar:
        for entry in entries:
            source, target, mode, owner = entry.split(":")
            uid, gid = map(int, owner.split("."))
            if source == "-":
                info = tarfile.TarInfo(target)
                info.type = tarfile.DIRTYPE
                data = None
            else:
                data = (root / source).open("rb")
                info = tar.gettarinfo(fileobj=data, arcname=target)
            info.mode, info.uid, info.gid = int(mode, 8), uid, gid
            try:
                tar.addfile(info, data)
            finally:
                if data is not None:
                    data.close()


if __name__ == "__main__":
    action, directory, *args = sys.argv[1:]
    if action == "render":
        render(pathlib.Path(directory), *args)
    elif action == "archive":
        archive(pathlib.Path(directory), args)
    else:
        sys.exit("Unknown fixture action")
