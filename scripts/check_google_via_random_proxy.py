#!/usr/bin/env python3
import argparse
import json
import sys
import urllib.error
import urllib.parse
import urllib.request


def fetch_random_node(control_base: str, timeout: float) -> dict:
    url = urllib.parse.urljoin(control_base.rstrip("/") + "/", "api/v1/proxies/random")
    req = urllib.request.Request(url, headers={"Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.loads(resp.read().decode("utf-8"))
    if not isinstance(data, dict) or "port" not in data:
        raise RuntimeError(f"控制接口返回异常: {data!r}")
    return data


def request_target_via_gateway(
    target_url: str,
    gateway_host: str,
    gateway_port: int,
    node_port: int,
    password: str,
    timeout: float,
) -> tuple[int, str, str]:
    proxy = f"http://{node_port}:{password}@{gateway_host}:{gateway_port}"
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({"http": proxy, "https": proxy})
    )
    req = urllib.request.Request(
        target_url,
        headers={"User-Agent": "mihomo-proxy-check/1.0"},
    )
    with opener.open(req, timeout=timeout) as resp:
        body = resp.read().decode("utf-8", errors="ignore")
        return resp.getcode(), resp.geturl(), body


def main() -> int:
    parser = argparse.ArgumentParser(
        description="获取随机节点并通过 proxy-gateway 访问目标 URL。"
    )
    parser.add_argument(
        "--control-url",
        default="http://127.0.0.1:3481",
        help="控制接口地址，默认 http://127.0.0.1:3481",
    )
    parser.add_argument(
        "--gateway-host",
        default="127.0.0.1",
        help="gateway 主机，默认 127.0.0.1",
    )
    parser.add_argument(
        "--gateway-port",
        type=int,
        default=3480,
        help="gateway HTTP 代理端口，默认 3480",
    )
    parser.add_argument(
        "--target-url",
        default="https://ip.123408.xyz/info",
        help="要访问的目标 URL，默认 https://ip.123408.xyz/info",
    )
    parser.add_argument(
        "--password",
        default="x",
        help="代理认证密码（用户名固定为节点端口），默认 x",
    )
    parser.add_argument(
        "--timeout",
        type=float,
        default=15.0,
        help="网络超时秒数，默认 15",
    )
    args = parser.parse_args()

    try:
        node = fetch_random_node(args.control_url, args.timeout)
        port = int(node["port"])
        status, final_url, body = request_target_via_gateway(
            args.target_url,
            args.gateway_host,
            args.gateway_port,
            port,
            args.password,
            args.timeout,
        )
        result = {
            "ok": True,
            "node": {
                "id": node.get("id"),
                "name": node.get("name"),
                "port": port,
                "protocol": node.get("protocol"),
                "server": node.get("server"),
            },
            "request": {
                "target": args.target_url,
                "final_url": final_url,
                "status": status,
            },
        }
        try:
            result["ip_check"] = json.loads(body)
        except json.JSONDecodeError:
            result["ip_check_raw"] = body
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0
    except urllib.error.HTTPError as e:
        print(f"请求失败 HTTP {e.code}: {e.reason}", file=sys.stderr)
    except urllib.error.URLError as e:
        print(f"请求失败: {e.reason}", file=sys.stderr)
    except Exception as e:  # noqa: BLE001
        print(f"执行失败: {e}", file=sys.stderr)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
