"""Local-only end-to-end test. Needs Go, local Docker images and Python Playwright."""

import argparse
import asyncio
import hashlib
import json
import os
import secrets
import select
import subprocess
import tempfile
import time
from contextlib import ExitStack
from pathlib import Path
from urllib.parse import urlsplit

from playwright.async_api import async_playwright

HERE = Path(__file__).resolve().parent
SERVICES = HERE.parents[3]
ORIGIN = "https://portal.invalid"
SUBMISSIONS = "/api/v1/library/submissions"


def run(*args, **kwargs):
    subprocess.run(args, check=True, stdout=subprocess.DEVNULL, **kwargs)


def build(tmp, name, module, package):
    cwd = SERVICES / module
    dest = cwd / package
    overlay = {str(dest / "isolated_test.go"): str(HERE / (name + "_test.go"))}
    if name == "stdio":
        source = dest / "main.go"
        (tmp / "main.go").write_text(
            source.read_text().replace("https://henukit.cn", ORIGIN)
        )
        overlay[str(source)] = str(tmp / "main.go")
    if name == "gateway":
        source = dest / "library_companion.go"
        (tmp / "page.go").write_text(
            source.read_text().replace(
                "librarydownload.PublicOSSHost", '"storage.invalid"'
            )
        )
        overlay[str(source)] = str(tmp / "page.go")
    (tmp / "overlay.json").write_text(json.dumps({"Replace": overlay}))
    run(
        "go",
        "test",
        "-c",
        "-overlay",
        tmp / "overlay.json",
        "-o",
        tmp / name,
        "./" + package,
        cwd=cwd,
    )


def start(stack, *args, **kwargs):
    process = subprocess.Popen(
        args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, **kwargs
    )

    def close():
        process.terminate()
        process.wait(timeout=10)

    stack.callback(close)
    return process


async def scenario(gateway, put, server, case, engine):
    async with async_playwright() as p:
        if engine == "chromium":
            browser = await p.chromium.launch(
                executable_path=os.getenv("CHROMIUM"),
                args=[
                    "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
                    "--no-proxy-server",
                ],
            )
        else:
            browser = await getattr(p, engine).launch()
        page = await browser.new_page(service_workers="block")
        page.set_default_timeout(8000)
        if engine == "chromium":
            await page.context.grant_permissions(
                ["local-network-access"], origin=ORIGIN
            )
        mode = "ok"
        puts = 0

        async def intercept(route):
            nonlocal puts
            request = route.request
            u = urlsplit(request.url)
            if u.hostname == "127.0.0.1":
                if mode == "disconnect":
                    return await route.abort()
                return await route.continue_()
            if u.hostname == "portal.invalid":
                if case == "expired" and u.path.endswith("/upload-intents"):
                    return await route.fulfill(status=403, body="")
                response = await route.fetch(url=gateway + u.path, max_redirects=0)
                if case == "signature-expired" and u.path.endswith("/upload-intents"):
                    envelope = await response.json()
                    envelope["data"]["expires_at"] = "2000-01-01T00:00:00Z"
                    return await route.fulfill(response=response, json=envelope)
                return await route.fulfill(
                    response=response,
                    body=(await response.body()).replace(
                        b"henukit.oss-cn-beijing.aliyuncs.com", b"storage.invalid"
                    ),
                )
            if u.hostname == "storage.invalid":
                puts += 1
                headers = {"Access-Control-Allow-Origin": ORIGIN}
                if case == "put-down":
                    return await route.fulfill(status=503, headers=headers)
                if mode == "fail":
                    return await route.fulfill(status=500, headers=headers)
                data = request.post_data_buffer
                if mode == "corrupt":
                    data = b"!" * len(data)
                response = await route.fetch(
                    url=put + u.path, post_data=data, max_redirects=0
                )
                return await route.fulfill(status=response.status, headers=headers)
            await route.abort()

        await page.route("**/*", intercept)

        def read_reply():
            if not select.select([server.stdout], [], [], 12)[0]:
                raise TimeoutError("No MCP response")
            return server.stdout.readline()

        seq = 0

        async def request(method, params):
            nonlocal seq
            seq += 1
            msg = dict(jsonrpc="2.0", method=method, params=params)
            if not method.startswith("notifications/"):
                msg["id"] = seq
            server.stdin.write(json.dumps(msg).encode() + b"\n")
            server.stdin.flush()
            while "id" in msg:
                line = await asyncio.to_thread(read_reply)
                response = json.loads(line)
                if response.get("id") == seq:
                    return response["result"]

        await request(
            "initialize",
            dict(
                protocolVersion="2025-06-18",
                capabilities={},
                clientInfo=dict(name="local-test", version="1"),
            ),
        )
        await request("notifications/initialized", {})

        async def call(name="preflight_library_submissions", **args):
            res = await request("tools/call", dict(name=name, arguments=args))
            body = json.dumps(res)
            assert not any(
                x in body
                for x in [
                    "signature",
                    "http",
                    "upload_url",
                    "secret",
                    "filename",
                    "source_note",
                ]
            )
            if res.get("isError"):
                state = res["content"][0]["text"].split()[0]
                print(name, state, flush=True)
                return {"state": state}
            print(name, res["structuredContent"]["state"], flush=True)
            return res["structuredContent"]

        assert (await call())["state"] == "browser_opened"
        target = server.stderr.readline().decode().strip()
        assert target.startswith(ORIGIN + SUBMISSIONS + "/companion#")
        response = await page.goto(target)
        if case == "entry-down":
            assert response.status == 503
            await page.get_by_text("投稿服务暂不可用", exact=False).wait_for()
            await page.wait_for_timeout(1000)
            assert (await call())["state"] == "submission_unavailable"
            assert puts == 0
            print("entry-down: unavailable reported to MCP")
            await browser.close()
            return
        await page.locator("#files").wait_for()
        await page.get_by_text("学生自主运营 · 非河南大学官方项目").wait_for()
        for width in (360, 390, 1440):
            await page.set_viewport_size({"width": width, "height": 900})
            assert await page.evaluate(
                "document.documentElement.scrollWidth <= innerWidth"
            )
            if os.getenv("TEST_SCREENSHOTS"):
                await page.screenshot(
                    path=Path(os.environ["TEST_SCREENSHOTS"])
                    / f"library-companion-{width}.png",
                    full_page=True,
                )
            for selector in ("#manifest", "#files", "#preview"):
                box = await page.locator(selector).bounding_box()
                assert round(box["height"], 3) >= 44, (
                    width,
                    selector,
                    box,
                    await page.locator("#message").inner_text(),
                )
        if case == "blocked":
            # WebKit blocks HTTPS to HTTP loopback as mixed content. This is
            # an explicit negative compatibility test, never a submission pass.
            for width in (360, 390):
                await page.set_viewport_size({"width": width, "height": 844})
                await page.get_by_text("Chrome 或 Firefox", exact=False).wait_for()
                for selector in ("#manifest", "#files", "#preview", "#confirm"):
                    assert await page.locator(selector).is_disabled()
                assert await page.locator("#consent").is_hidden() and puts == 0
                assert await page.evaluate(
                    "document.documentElement.scrollWidth<=innerWidth"
                )
                print(
                    "WebKit",
                    width,
                    "loopback unavailable, submission blocked",
                    flush=True,
                )
            await browser.close()
            return
        await page.keyboard.press("Tab")
        assert await page.locator("#manifest").evaluate(
            "el => el === document.activeElement"
        )

        await page.wait_for_timeout(900)
        assert (await call())["state"] == "not_ready"

        def file(name, content):
            return dict(name=name, mimeType="text/plain", buffer=content)

        count = {"full": 20, "recovery": 4}.get(case, 2)
        files = [file(f"note{i}.txt", f"synthetic {i}".encode()) for i in range(count)]
        rows = [
            dict(
                original_filename=f["name"],
                subject="合成课程",
                title="合成笔记",
                material_type="note",
                attribution_mode="anonymous",
                attribution_role="author",
                source_type="personal-note",
                source_note="本人整理的测试笔记",
                license_status="learning-reference",
                sha256=hashlib.sha256(f["buffer"]).hexdigest(),
            )
            for f in files
        ]

        async def mine():
            return await page.evaluate(
                "async path => (await (await fetch(path)).json()).data.submissions",
                SUBMISSIONS + "/mine",
            )

        async def preview(items):
            await page.locator("#files").set_input_files(files)
            await page.locator("#manifest").set_input_files(
                file("batch.json", json.dumps(items).encode())
            )
            await page.locator("#preview").click()

        async def confirm():
            await page.locator("#privacy").check()
            await page.locator("#copyright").check()
            await page.locator("#confirm").click()

        if case == "disconnect":
            await page.evaluate("""() => {
                File.prototype.text = () => new Promise((_,reject) => {
                    window.finishRead = () => reject(new Error("failed"));
                });
            }""")
            await preview(rows)
            await page.wait_for_function("() => !!window.finishRead")
            mode = "disconnect"
            await page.get_by_text("本机连接已断开", exact=False).wait_for()
            await page.evaluate("() => window.finishRead()")
            assert "本机连接已断开" in await page.locator("#message").inner_text()
            assert await page.locator("#preview").is_disabled() and puts == 0
            await browser.close()
            return
        if case == "mobile":
            for index, width in enumerate([360, 390]):
                await page.set_viewport_size({"width": width, "height": 844})
                await preview(rows)
                await page.locator("#privacy").wait_for()
                assert await page.evaluate(
                    "document.documentElement.scrollWidth<=innerWidth"
                )
                await confirm()
                batch = await call()
                assert batch["state"] == "confirmed"
                result = await call(
                    "submit_library_material", batch=batch["batch"], index=index + 1
                )
                status = await call(
                    "get_library_submission_status",
                    batch=batch["batch"],
                    index=index + 1,
                )
                assert result == status and result["state"] == "pending_review"
                await page.locator("#revoke").click()
                print(engine, width, "pending_review", flush=True)
            await preview(rows)
            await page.locator("#privacy").wait_for()
            mode = "disconnect"
            await page.get_by_text("本机连接已断开", exact=False).wait_for()
            assert await page.locator("#confirm").is_disabled()
            assert puts == 2
            await browser.close()
            return
        if case != "recovery":
            await preview(rows)
            await page.locator("#privacy").wait_for()
            assert await page.locator("article").count() == count
            assert not await page.locator("#privacy").is_checked()
            assert not await page.locator("#copyright").is_checked()
            await confirm()
            await page.wait_for_timeout(1000)
            batch = await call()
            assert batch["state"] == "confirmed" and batch["count"] == count

            async def send(index):
                return await call(
                    "submit_library_material", batch=batch["batch"], index=index
                )

            if case == "signature-expired":
                assert (await send(1))["state"] == "upload_expired"
                await page.get_by_text("24 小时", exact=False).wait_for()
                assert puts == 0 and await page.locator("#consent").is_hidden()
            elif case == "expired":
                assert (await send(1))["state"] == "session_expired"
                assert await page.locator("#confirm").is_disabled()
                assert await page.locator("#files").is_disabled()
                assert (await call())["state"] == "browser_opened"
                assert server.stderr.readline().decode().strip() != target and puts == 0
            elif case == "full":
                ids = set()
                for index in range(1, count + 1):
                    result = await send(index)
                    assert result["state"] == "pending_review"
                    ids.add(result["submission_id"])
                records = await mine()
                assert puts == len(ids) == len(records) == 20
                assert {r["id"] for r in records} == ids
                assert {r["sha256"] for r in records} == {row["sha256"] for row in rows}
                assert all(r["status"] == "pending_review" for r in records)
                print("one selection, one confirmation, 20 distinct pending_review")
            else:
                assert (await send(1))["state"] == "submission_unavailable"
                await page.get_by_text("投稿服务暂不可用", exact=False).wait_for()
                assert (
                    "停止授权并清空本批" in await page.locator("#message").inner_text()
                )
                assert (await send(2))["state"] == "submission_unavailable"
                records = await mine()
                if case == "intent-down":
                    assert puts == 0 and records == []
                else:
                    assert (
                        puts == len(records) == 1
                        and records[0]["status"] == "uploading"
                    )
                    status = await call(
                        "get_library_submission_status", batch=batch["batch"], index=1
                    )
                    assert status["state"] == "uploading"
                print(case, "stopped without pending_review", flush=True)
            await browser.close()
            return

        with tempfile.TemporaryDirectory() as staging:
            oversized = Path(staging) / "oversize.txt"
            with oversized.open("wb") as out:
                out.truncate(100_000_001)
            await page.locator("#files").set_input_files(oversized)
            big = dict(rows[0], original_filename=oversized.name)
            await page.locator("#manifest").set_input_files(
                file("batch.json", json.dumps([big]).encode())
            )
            await page.locator("#preview").click()
            await page.get_by_text("文件大小须在", exact=False).wait_for()
            assert await page.locator("#consent").is_hidden() and puts == 0
        await preview([dict(r, original_filename="missing.txt") for r in rows])
        await page.get_by_role("alert").filter(has_text="文件名").wait_for()
        assert await page.locator("#files").get_attribute("aria-invalid") == "true"
        assert (
            await page.locator("#files").get_attribute("aria-describedby")
            == "selection-error"
        )
        await preview([dict(r, material_type="textbook") for r in rows])
        await page.get_by_text("教材须有", exact=False).wait_for()
        await preview([dict(r, sha256="0" * 64) for r in rows])
        await page.get_by_text("摘要不符", exact=False).wait_for()
        original = files[-1]
        files[-1] = file(original["name"], files[0]["buffer"])
        duplicate_rows = list(rows)
        duplicate_rows[-1] = dict(rows[-1], sha256=rows[0]["sha256"])
        await preview(duplicate_rows)
        await page.get_by_text("移除重复", exact=False).wait_for()
        files[-1] = original
        await preview(rows)
        await page.locator("#privacy").wait_for()
        await page.get_by_text("个人学习参考", exact=False).first.wait_for()
        assert not await page.locator("#privacy").is_checked()
        assert not await page.locator("#copyright").is_checked()
        await page.wait_for_timeout(1000)
        batch = await call()
        assert batch["state"] == "preview" and batch["count"] == 4
        submit = "submit_library_material"
        status = "get_library_submission_status"

        async def check(i, expected, name=submit, key=batch["batch"]):
            value = await call(name, batch=key, index=i)
            assert value["state"] == expected, (value["state"], expected)
            return value.get("submission_id")

        await check(1, "not_confirmed")
        await page.locator("#privacy").check()
        await check(1, "not_confirmed")
        assert puts == 0
        await page.locator("#copyright").check()
        await page.locator("#confirm").click()
        await check(1, "batch_changed", key="b" * 64)
        assert (await call())["state"] == "confirmed"
        mode = "fail"
        await check(1, "upload_failed")
        old = await check(1, "uploading", status)
        mode = "ok"
        assert old == await check(1, "pending_review")
        assert old == await check(1, "pending_review", status)
        assert old == await check(1, "pending_review")
        assert puts == 2
        mode = "corrupt"
        await check(2, "digest_mismatch")
        await page.get_by_text("文件摘要不符", exact=False).wait_for()
        mode = "ok"
        await check(2, "not_ready")
        await preview([dict(r, title="新标题") for r in rows])
        await page.locator("#privacy").wait_for()
        assert (
            not await page.locator("#privacy").is_checked()
            and not await page.locator("#copyright").is_checked()
        )
        changed = await call()
        assert changed["batch"] != batch["batch"] and changed["state"] == "preview"
        await check(2, "batch_changed")
        await preview(rows)

        await confirm()
        assert old == await check(1, "pending_review")
        assert puts == 3
        await check(2, "pending_review")
        await check(3, "pending_review")
        await page.locator("#revoke").click()
        await preview([dict(r, title="另一标题") for r in rows])
        await confirm()
        changed = await call()
        await check(1, "duplicate", key=changed["batch"])
        await check(4, "rate_limited", key=changed["batch"])
        records = await mine()
        assert len(records) == 3 and all(
            s["status"] == "pending_review" for s in records
        )
        print("mine: 3 pending_review, no extra records", flush=True)
        await browser.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--engine", choices=["chromium", "firefox", "webkit"], default="chromium"
    )
    parser.add_argument(
        "--case",
        choices=[
            "recovery",
            "mobile",
            "expired",
            "signature-expired",
            "disconnect",
            "blocked",
            "full",
            "entry-down",
            "intent-down",
            "put-down",
            "finalize-down",
        ],
        default="recovery",
    )
    args = parser.parse_args()
    case = args.case
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, ExitStack() as stack:
        tmp = Path(folder)
        build(tmp, "library", "library", "tests")
        build(tmp, "gateway", "portal-gateway", "internal/httpapi")
        build(tmp, "stdio", "library-mcp", "cmd/submissions")

        def container(image, port, *flags):
            cid = subprocess.check_output(
                [
                    "docker",
                    "run",
                    "-d",
                    "--rm",
                    "--pull=never",
                    "-p",
                    f"127.0.0.1::{port}",
                    *flags,
                    image,
                ],
                text=True,
            ).strip()
            stack.callback(run, "docker", "rm", "-f", cid)
            addr = subprocess.check_output(
                ["docker", "port", cid, str(port)], text=True
            ).strip()
            assert addr.startswith("127.0.0.1:")
            return cid, addr

        if os.getenv("DOCKER_HOST") and not os.environ["DOCKER_HOST"].startswith(
            "unix://"
        ):
            raise RuntimeError("A local Docker socket is required")
        assert subprocess.check_output(
            [
                "docker",
                "context",
                "inspect",
                "--format",
                "{{ .Endpoints.docker.Host }}",
            ],
            text=True,
        ).startswith("unix://")
        pw = secrets.token_hex(24)
        pg, addr = container(
            "postgres:16-alpine", 5432, "-e", "POSTGRES_PASSWORD=" + pw
        )
        _, redis_addr = container("redis:7-alpine", 6379)
        db = f"postgres://postgres:{pw}@{addr}/postgres?sslmode=disable"
        for _ in range(100):
            if (
                subprocess.run(
                    [
                        "docker",
                        "exec",
                        pg,
                        "pg_isready",
                        "-h",
                        "127.0.0.1",
                        "-U",
                        "postgres",
                    ],
                    capture_output=True,
                ).returncode
                == 0
            ):
                break
            time.sleep(0.2)
        else:
            raise RuntimeError("temporary postgres did not start")
        for migration in sorted((SERVICES / "library/db/migrations").glob("*.up.sql")):
            run(
                "docker",
                "exec",
                "-i",
                pg,
                "psql",
                "-X",
                "-v",
                "ON_ERROR_STOP=1",
                "-U",
                "postgres",
                input=migration.read_bytes(),
            )
        library = start(
            stack,
            tmp / "library",
            "-test.run=^TestIsolatedLibrary$",
            env=dict(
                os.environ,
                LIBRARY_TEST_DATABASE_URL=db,
                TEST_CASE=case,
                LIBRARY_TEST_REDIS_ADDR=redis_addr,
            ),
        )
        owner, put = library.stdout.readline().decode().split()
        assert owner.startswith("http://127.0.0.1:") and put.startswith(
            "http://127.0.0.1:"
        )
        gateway = start(
            stack,
            tmp / "gateway",
            "-test.run=^TestIsolatedGateway$",
            env=dict(os.environ, TEST_OWNER=owner, TEST_CASE=case),
        )
        base = gateway.stdout.readline().decode().strip()
        assert base.startswith("http://127.0.0.1:"), base
        server = start(
            stack,
            tmp / "stdio",
            "-test.run=^TestIsolatedStdio$",
            stderr=subprocess.PIPE,
        )
        asyncio.run(scenario(base, put, server, case, args.engine))


if __name__ == "__main__":
    main()
