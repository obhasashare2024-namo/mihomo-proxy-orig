#!/usr/bin/env ruby
# frozen_string_literal: true

require 'base64'
require 'json'
require 'open-uri'
require 'optparse'
require 'shellwords'
require 'yaml'

options = {
  db_path: 'generated/proxy.db',
  config_path: 'generated/config.yaml',
  compose_path: 'generated/docker-compose.yml',
  publish_bind: '127.0.0.1',
  listener_bind: '0.0.0.0',
  listener_type: 'socks',
  apply: false
}

OptionParser.new do |opts|
  opts.banner = 'Usage: ruby scripts/sync_mihomo_from_db.rb [options]'
  opts.on('--db-path FILE', 'SQLite 路径，默认 generated/proxy.db') { |v| options[:db_path] = v }
  opts.on('--config-path FILE', '输出 config.yaml 路径') { |v| options[:config_path] = v }
  opts.on('--compose-path FILE', '输出 docker-compose.yml 路径') { |v| options[:compose_path] = v }
  opts.on('--publish-bind ADDR', 'Docker 对外发布地址，默认 127.0.0.1') { |v| options[:publish_bind] = v }
  opts.on('--listener-bind ADDR', 'listener 监听地址，默认 0.0.0.0') { |v| options[:listener_bind] = v }
  opts.on('--listener-type TYPE', 'listener 类型：socks/mixed/http，默认 socks') { |v| options[:listener_type] = v }
  opts.on('--apply', '生成后直接 docker compose up -d') { options[:apply] = true }
end.parse!

def run_sql_json(db_path, sql)
  cmd = %(sqlite3 -json #{Shellwords.escape(db_path)} #{Shellwords.escape(sql)})
  out = `#{cmd}`
  raise "执行 sqlite3 失败: #{sql}" unless $?.success?

  parsed = JSON.parse(out)
  parsed.is_a?(Array) ? parsed : []
end

def normalize_proxies(proxies)
  used = {}
  proxies.each_with_index.map do |proxy, idx|
    p = proxy.transform_keys(&:to_s)
    base_name = p['name'].to_s.strip
    base_name = "node-#{idx + 1}" if base_name.empty?

    name = base_name
    suffix = 2
    while used[name]
      name = "#{base_name}-#{suffix}"
      suffix += 1
    end
    used[name] = true
    p['name'] = name
    p
  end.sort_by { |item| item['name'].to_s }
end

def ensure_unique_proxy_names(proxies)
  used = {}
  proxies.each_with_index.map do |proxy, idx|
    p = proxy.transform_keys(&:to_s)
    base_name = p['name'].to_s.strip
    base_name = "node-#{idx + 1}" if base_name.empty?

    name = base_name
    suffix = 2
    while used[name]
      name = "#{base_name}-#{suffix}"
      suffix += 1
    end
    used[name] = true
    p['name'] = name
    p
  end
end

def decode_possible_base64(content)
  compact = content.gsub(/[\r\n\s]/, '')
  return nil if compact.empty?

  decoded = Base64.strict_decode64(compact)
  decoded
rescue ArgumentError
  nil
end

def parse_yaml_proxies(raw)
  data = YAML.safe_load(raw, permitted_classes: [], aliases: true)
  return [] unless data.is_a?(Hash)

  proxies = data['proxies'] || data[:proxies]
  return [] unless proxies.is_a?(Array)

  normalize_proxies(proxies)
rescue Psych::Exception
  []
end

def decode_base64_any(raw)
  trimmed = raw.to_s.strip
  trimmed = trimmed + ('=' * ((4 - trimmed.length % 4) % 4))
  [
    Base64.method(:strict_decode64),
    ->(value) { Base64.urlsafe_decode64(value) }
  ].each do |decoder|
    begin
      return decoder.call(trimmed)
    rescue ArgumentError
      next
    end
  end
  raise 'invalid base64'
end

def parse_standard_uri(line)
  uri = URI.parse(line)
  name = URI.decode_www_form_component(uri.fragment.to_s)
  host = uri.host
  port = uri.port
  scheme = uri.scheme
  query = URI.decode_www_form(uri.query.to_s).to_h

  if scheme == 'ss' && (host.nil? || host.empty?) && uri.opaque
    opaque = uri.opaque.split('?').first
    decoded = decode_base64_any(opaque)
    creds, endpoint = decoded.split('@', 2)
    method, password = creds.to_s.split(':', 2)
    host, port_str = endpoint.to_s.split(':', 2)
    port = port_str.to_i
    return {
      'name' => name,
      'type' => 'ss',
      'server' => host,
      'port' => port,
      'cipher' => method,
      'password' => password
    }
  end

  proxy = {
    'name' => name,
    'type' => scheme,
    'server' => host,
    'port' => port
  }

  case scheme
  when 'trojan'
    proxy['password'] = uri.user
  when 'vless'
    proxy['uuid'] = uri.user
  when 'ss'
    user_info = URI.decode_www_form_component(uri.userinfo.to_s)
    unless user_info.empty?
      if !uri.password && !user_info.include?(':')
        user_info = decode_base64_any(user_info)
      end
      method, password = user_info.split(':', 2)
      proxy['cipher'] = method
      proxy['password'] = password
    end
  end

  proxy['sni'] = query['sni'] if query['sni']
  proxy['servername'] = query['sni'] if query['sni'] && scheme == 'vless'
  proxy['skip-cert-verify'] = %w[1 true].include?(query['allowInsecure'].to_s.downcase)
  proxy['network'] = query['type'] if query['type']
  proxy['udp'] = true unless scheme == 'http'

  if query['type'] == 'ws'
    proxy['ws-opts'] = {
      'path' => query['path'].to_s,
      'headers' => {}
    }
    host_header = query['host'] || query['peer']
    proxy['ws-opts']['headers']['Host'] = host_header if host_header && !host_header.empty?
  end

  if query['type'] == 'grpc'
    proxy['grpc-opts'] = { 'grpc-service-name' => query['serviceName'].to_s }
  end

  proxy
end

def parse_vmess_uri(line)
  payload = decode_base64_any(line.delete_prefix('vmess://'))
  raw = JSON.parse(payload)
  proxy = {
    'name' => raw['ps'].to_s,
    'type' => 'vmess',
    'server' => raw['add'].to_s,
    'port' => raw['port'].to_i,
    'uuid' => raw['id'].to_s,
    'alterId' => raw['aid'].to_i,
    'cipher' => raw['scy'].to_s.empty? ? 'auto' : raw['scy'].to_s,
    'tls' => raw['tls'].to_s == 'tls'
  }
  network = raw['net'].to_s
  proxy['network'] = network unless network.empty?
  if network == 'ws'
    proxy['ws-opts'] = {
      'path' => raw['path'].to_s,
      'headers' => {}
    }
    proxy['ws-opts']['headers']['Host'] = raw['host'].to_s unless raw['host'].to_s.empty?
  end
  proxy
end

def parse_uri_proxies(raw)
  proxies = raw.lines.map(&:strip).reject(&:empty?).each_with_object([]) do |line, acc|
    begin
      proxy = if line.start_with?('vmess://')
                parse_vmess_uri(line)
              else
                parse_standard_uri(line)
              end
      acc << proxy if proxy
    rescue StandardError
      next
    end
  end
  normalize_proxies(proxies)
end

def fetch_subscription_proxies(url)
  raw = URI.open(url, 'User-Agent' => 'mihomo-proxy-sync/1.0', read_timeout: 30, open_timeout: 15, proxy: nil, &:read)
  proxies = parse_yaml_proxies(raw)
  return proxies unless proxies.empty?

  decoded = decode_possible_base64(raw)
  if decoded
    proxies = parse_yaml_proxies(decoded)
    return proxies unless proxies.empty?
    return parse_uri_proxies(decoded)
  end

  parse_uri_proxies(raw)
end

def build_proxy_lookup(current_config_path, subscriptions)
  lookup = {}
  by_port = {}

  if File.exist?(current_config_path)
    current = YAML.safe_load(File.read(current_config_path), permitted_classes: [], aliases: true)
    if current.is_a?(Hash)
      proxy_map = {}
      Array(current['proxies']).each do |proxy|
        proxy_map[proxy['name']] = proxy if proxy.is_a?(Hash)
      end
      Array(current['listeners']).each do |listener|
        next unless listener.is_a?(Hash)

        proxy = proxy_map[listener['proxy']]
        next unless proxy

        port = listener['port'].to_i
        by_port[port] = Marshal.load(Marshal.dump(proxy))
        key = [proxy['name'].to_s, proxy['server'].to_s, proxy['type'].to_s].join('|')
        lookup[key] ||= Marshal.load(Marshal.dump(proxy))
      end
    end
  end

  subscriptions.each do |sub|
    next unless sub['enabled'].to_i == 1

    fetch_subscription_proxies(sub['url']).each do |proxy|
      key = [proxy['name'].to_s, proxy['server'].to_s, proxy['type'].to_s].join('|')
      lookup[key] = proxy
    end
  rescue StandardError => e
    warn "订阅回填失败 #{sub['name'] || sub['id']}: #{e.message}"
  end

  [lookup, by_port]
end

def build_mihomo_config(listener_bind, proxies, ports, base_config = nil, listener_type: 'socks')
  controller_listen = listener_bind == '0.0.0.0' ? '0.0.0.0:9090' : '127.0.0.1:9090'
  listeners = proxies.each_with_index.map do |proxy, idx|
    listener = {
      'name' => "socks-#{idx + 1}",
      'type' => listener_type,
      'listen' => listener_bind,
      'port' => ports[idx],
      'proxy' => proxy['name']
    }
    listener['udp'] = true unless listener_type == 'http'
    listener
  end

  cfg = if base_config.is_a?(Hash)
          Marshal.load(Marshal.dump(base_config))
        else
          {
            'allow-lan' => listener_bind != '127.0.0.1',
            'bind-address' => listener_bind == '0.0.0.0' ? '*' : listener_bind,
            'mode' => 'rule',
            'log-level' => 'info',
            'ipv6' => false
          }
        end

  cfg['allow-lan'] = listener_bind != '127.0.0.1'
  cfg['bind-address'] = listener_bind == '0.0.0.0' ? '*' : listener_bind
  cfg['external-controller'] = controller_listen
  cfg['proxies'] = proxies
  cfg['listeners'] = listeners
  cfg['proxy-groups'] = [
    {
      'name' => 'DEFAULT',
      'type' => 'select',
      'proxies' => proxies.map { |item| item['name'] }
    }
  ]
  cfg['rules'] = ['MATCH,DEFAULT']
  cfg
end

def build_compose(publish_bind, ports)
  lines = []
  lines << 'services:'
  lines << '  mihomo:'
  lines << '    image: metacubex/mihomo:latest'
  lines << '    container_name: mihomo-multi-socks'
  lines << '    restart: unless-stopped'
  lines << '    environment:'
  lines << '      TZ: Asia/Shanghai'
  lines << '    volumes:'
  lines << '      - ./config.yaml:/root/.config/mihomo/config.yaml:ro'
  lines << '    ports:'
  lines << '      - "127.0.0.1:9090:9090"'
  ports.each do |port|
    lines << %(      - "#{publish_bind}:#{port}:#{port}")
  end
  lines.join("\n") + "\n"
end

nodes = run_sql_json(options[:db_path], 'SELECT id,name,port,protocol,server,enabled FROM nodes WHERE enabled=1 ORDER BY port ASC;')
subscriptions = run_sql_json(options[:db_path], 'SELECT id,name,url,enabled FROM subscriptions ORDER BY created_at ASC;')
lookup, by_port = build_proxy_lookup(options[:config_path], subscriptions)

resolved = []
unresolved = []

nodes.each do |node|
  key = [node['name'].to_s, node['server'].to_s, node['protocol'].to_s].join('|')
  proxy = lookup[key]
  proxy ||= by_port[node['port'].to_i]

  if proxy.nil?
    unresolved << node
    next
  end

  proxy = Marshal.load(Marshal.dump(proxy))
  proxy['name'] = node['name']
  proxy['server'] = node['server'] if node['server']
  proxy['type'] = node['protocol'] if node['protocol']
  resolved << [node['port'].to_i, proxy]
end

if unresolved.any?
  warn '以下节点缺少原始配置，无法同步到 mihomo：'
  unresolved.each do |node|
    warn "- #{node['port']} #{node['name']} (#{node['protocol']} #{node['server']})"
  end
  exit 1
end

base_config = File.exist?(options[:config_path]) ? YAML.safe_load(File.read(options[:config_path]), permitted_classes: [], aliases: true) : nil
ports = resolved.map(&:first)
proxies = ensure_unique_proxy_names(resolved.map(&:last))
config = build_mihomo_config(options[:listener_bind], proxies, ports, base_config, listener_type: options[:listener_type])
compose = build_compose(options[:publish_bind], ports)

File.write(options[:config_path], YAML.dump(config))
File.write(options[:compose_path], compose)

puts "已同步 #{proxies.size} 个节点到 mihomo 配置"
puts "- #{options[:config_path]}"
puts "- #{options[:compose_path]}"

if options[:apply]
  compose_dir = File.dirname(options[:compose_path])
  compose_file = File.basename(options[:compose_path])
  cmd = %(cd #{Shellwords.escape(compose_dir)} && docker compose -f #{Shellwords.escape(compose_file)} up -d)
  puts `#{cmd}`
  raise 'docker compose up -d 失败' unless $?.success?
end
