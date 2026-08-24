#!/usr/bin/env python3
import argparse
import base64
import urllib.parse
import yaml
from typing import List, Dict


def b64decode_loose(s: str) -> str:
    s = s.strip()
    pad = '=' * ((4 - len(s) % 4) % 4)
    return base64.b64decode(s + pad).decode('utf-8', errors='ignore')


def parse_ss(uri: str) -> Dict:
    p = urllib.parse.urlsplit(uri)
    name = urllib.parse.unquote(p.fragment) if p.fragment else 'ss-node'

    userinfo = p.username or ''
    if not userinfo and p.netloc and '@' not in p.netloc:
        # legacy ss://BASE64
        decoded = b64decode_loose(p.netloc)
        if '@' in decoded:
            method_pass, host_port = decoded.split('@', 1)
            method, password = method_pass.split(':', 1)
            host, port = host_port.rsplit(':', 1)
            return {
                'name': name,
                'type': 'ss',
                'server': host,
                'port': int(port),
                'cipher': method,
                'password': password,
                'udp': True,
            }

    # common form: ss://BASE64@host:port OR ss://method:password@host:port
    if userinfo and ':' not in userinfo:
        decoded = b64decode_loose(userinfo)
    else:
        decoded = userinfo

    if ':' not in decoded:
        raise ValueError(f'invalid ss userinfo: {userinfo}')

    method, password = decoded.split(':', 1)
    return {
        'name': name,
        'type': 'ss',
        'server': p.hostname,
        'port': int(p.port),
        'cipher': method,
        'password': password,
        'udp': True,
    }


def parse_vless(uri: str) -> Dict:
    p = urllib.parse.urlsplit(uri)
    q = urllib.parse.parse_qs(p.query)
    name = urllib.parse.unquote(p.fragment) if p.fragment else 'vless-node'

    network = q.get('type', ['tcp'])[0]
    sec = q.get('security', ['none'])[0]
    node = {
        'name': name,
        'type': 'vless',
        'server': p.hostname,
        'port': int(p.port),
        'uuid': urllib.parse.unquote(p.username or ''),
        'udp': True,
        'network': network,
    }
    if sec == 'tls':
        node['tls'] = True
    sni = q.get('sni', [None])[0]
    if sni:
        node['servername'] = sni
    host = q.get('host', [None])[0]
    path = q.get('path', [None])[0]
    if network == 'ws':
        ws = {}
        if path:
            ws['path'] = path
        if host:
            ws['headers'] = {'Host': host}
        if ws:
            node['ws-opts'] = ws
    elif network == 'httpupgrade':
        hu = {}
        if host:
            hu['host'] = host
        if path:
            hu['path'] = path
        if hu:
            node['httpupgrade-opts'] = hu
    return node


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--input', required=True, help='URI subscription raw file or base64 file')
    ap.add_argument('--output', required=True, help='Output clash yaml')
    ap.add_argument('--input-is-base64', action='store_true')
    args = ap.parse_args()

    raw = open(args.input, 'r', encoding='utf-8', errors='ignore').read().strip()
    text = b64decode_loose(raw) if args.input_is_base64 else raw

    lines = [x.strip() for x in text.splitlines() if x.strip()]
    proxies: List[Dict] = []
    failed: List[str] = []

    for line in lines:
        try:
            if line.startswith('ss://'):
                proxies.append(parse_ss(line))
            elif line.startswith('vless://'):
                proxies.append(parse_vless(line))
            else:
                failed.append(line)
        except Exception:
            failed.append(line)

    out = {'proxies': proxies}
    with open(args.output, 'w', encoding='utf-8') as f:
        yaml.safe_dump(out, f, allow_unicode=True, sort_keys=False)

    print(f'total={len(lines)} parsed={len(proxies)} failed={len(failed)}')
    if failed:
        with open(args.output + '.failed.txt', 'w', encoding='utf-8') as f:
            for x in failed:
                f.write(x + '\n')
        print('failed lines saved to', args.output + '.failed.txt')


if __name__ == '__main__':
    main()
