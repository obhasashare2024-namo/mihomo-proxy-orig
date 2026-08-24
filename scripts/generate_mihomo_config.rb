#!/usr/bin/env ruby
# frozen_string_literal: true

require 'optparse'
require 'open-uri'
require 'yaml'
require 'base64'
require 'fileutils'
require 'digest'
require 'time'

options = {
  output_dir: 'generated',
  listener_bind: '0.0.0.0',
  publish_bind: '127.0.0.1',
  listener_type: 'socks',
  port_start: 40_000,
  port_end: 55_000
}

OptionParser.new do |opts|
  opts.banner = 'Usage: ruby scripts/generate_mihomo_config.rb [--subscription-url URL | --subscription-file FILE] [options]'

  opts.on('--subscription-url URL', 'Clash 订阅地址') { |v| options[:subscription_url] = v }
  opts.on('--subscription-file FILE', '本地订阅文件（原始内容）') { |v| options[:subscription_file] = v }
  opts.on('--output-dir DIR', '输出目录，默认 generated') { |v| options[:output_dir] = v }
  opts.on('--listener-bind ADDR', '容器内/本机监听地址，默认 0.0.0.0') { |v| options[:listener_bind] = v }
  opts.on('--listener-type TYPE', 'listener 类型：socks/mixed/http，默认 socks') { |v| options[:listener_type] = v }
  opts.on('--listener-rule NAME', '为每个 listener 设置 rule，并自动创建 sub-rules.<NAME> 空规则集（用于隔离全局 rules）') { |v| options[:listener_rule] = v }
  opts.on('--publish-bind ADDR', 'Docker 对外发布地址，默认 127.0.0.1') { |v| options[:publish_bind] = v }
  opts.on('--port-start N', Integer, '起始端口，默认 40000') { |v| options[:port_start] = v }
  opts.on('--port-end N', Integer, '结束端口，默认 55000') { |v| options[:port_end] = v }
  opts.on('--db-path FILE', 'SQLite 输出路径，默认 <output-dir>/proxy.db') { |v| options[:db_path] = v }
  opts.on('--migration-file FILE', '迁移 SQL 路径，默认 migrations/001_init.sql') { |v| options[:migration_file] = v }
  opts.on('--base-config FILE', '基于已有 mihomo 配置模板生成（保留 dns/rules/tun 等）') { |v| options[:base_config] = v }
end.parse!

if options[:subscription_url].to_s.strip.empty? && options[:subscription_file].to_s.strip.empty?
  warn '错误：必须提供 --subscription-url 或 --subscription-file'
  exit 1
end

if !options[:subscription_url].to_s.strip.empty? && !options[:subscription_file].to_s.strip.empty?
  warn '错误：--subscription-url 与 --subscription-file 只能二选一'
  exit 1
end

if options[:port_start] >= options[:port_end]
  warn '错误：port-start 必须小于 port-end'
  exit 1
end

listener_type = options[:listener_type].to_s.strip.downcase
allowed_listener_types = %w[socks mixed http]
unless allowed_listener_types.include?(listener_type)
  warn "错误：listener-type 仅支持 #{allowed_listener_types.join('/')}"
  exit 1
end

def fetch_text(url)
  URI.open(url, 'User-Agent' => 'mihomo-proxy-generator/1.0', read_timeout: 30, open_timeout: 15, &:read)
end

def read_local_file(path)
  File.read(path)
rescue Errno::ENOENT
  raise "订阅文件不存在: #{path}"
end

def decode_possible_base64(content)
  compact = content.gsub(/[\r\n\s]/, '')
  return nil if compact.empty?

  decoded = Base64.strict_decode64(compact)
  return nil unless decoded.include?('proxies:') || decoded.include?('proxy-providers:')

  decoded
rescue ArgumentError
  nil
end

def load_clash_yaml(raw)
  begin
    data = YAML.safe_load(raw, permitted_classes: [], aliases: true)
    return data if data.is_a?(Hash)
  rescue Psych::Exception
    # ignore and try base64
  end

  decoded = decode_possible_base64(raw)
  raise '订阅内容不是可解析的 Clash YAML 或 Base64 YAML' if decoded.nil?

  data = YAML.safe_load(decoded, permitted_classes: [], aliases: true)
  raise '解码后内容不是 YAML 对象' unless data.is_a?(Hash)

  data
rescue Psych::Exception => e
  raise "YAML 解析失败: #{e.message}"
end

def normalize_proxies(proxies)
  raise '订阅中未找到 proxies 列表' unless proxies.is_a?(Array) && !proxies.empty?

  used = {}
  proxies.each_with_index.map do |p, idx|
    raise "proxies[#{idx}] 不是对象" unless p.is_a?(Hash)

    base_name = (p['name'] || p[:name] || "node-#{idx + 1}").to_s.strip
    base_name = "node-#{idx + 1}" if base_name.empty?

    name = base_name
    i = 2
    while used[name]
      name = "#{base_name}-#{i}"
      i += 1
    end
    used[name] = true

    p = p.transform_keys(&:to_s)
    p['name'] = name
    p
  end
end

def occupied_tcp_ports
  out = `lsof -nP -iTCP -sTCP:LISTEN 2>/dev/null`
  ports = {}
  out.each_line do |line|
    m = line.match(/:(\d+)\s*\(LISTEN\)/)
    ports[m[1].to_i] = true if m
  end
  ports
end

def allocate_ports(count, start_port, end_port)
  occupied = occupied_tcp_ports
  ports = []

  (start_port..end_port).each do |port|
    next if occupied[port]

    ports << port
    occupied[port] = true
    break if ports.length >= count
  end

  if ports.length < count
    raise "可用端口不足：需要 #{count} 个，仅找到 #{ports.length} 个（范围 #{start_port}-#{end_port}）"
  end

  ports
end

def ensure_sub_rule(cfg, rule_name)
  return if rule_name.to_s.strip.empty?

  cfg['sub-rules'] ||= {}
  raise 'sub-rules 不是对象' unless cfg['sub-rules'].is_a?(Hash)

  cfg['sub-rules'][rule_name] ||= []
end

def build_mihomo_config(listener_bind, proxies, ports, base_config = nil, listener_type: 'socks', listener_rule: nil)
  controller_listen = listener_bind == '0.0.0.0' ? '0.0.0.0:9090' : '127.0.0.1:9090'

  listeners = proxies.each_with_index.map do |proxy, idx|
    l = {
      'name' => "socks-#{idx + 1}",
      'type' => listener_type,
      'listen' => listener_bind,
      'port' => ports[idx],
      'proxy' => proxy['name']
    }
    l['udp'] = true unless listener_type == 'http'
    l['rule'] = listener_rule unless listener_rule.to_s.strip.empty?
    l
  end

  if base_config.is_a?(Hash)
    cfg = Marshal.load(Marshal.dump(base_config))
    cfg['allow-lan'] = listener_bind != '127.0.0.1'
    cfg['bind-address'] = listener_bind == '0.0.0.0' ? '*' : listener_bind
    # In docker, bind to 0.0.0.0 so port mapping works; on host-only usage, keep it on loopback.
    cfg['external-controller'] ||= controller_listen
    cfg['proxies'] = proxies
    cfg['listeners'] = listeners
    ensure_sub_rule(cfg, listener_rule)
    # 避免模板中策略组引用旧节点导致启动失败：统一重建可用策略组和规则
    cfg['proxy-groups'] = [
      {
        'name' => 'DEFAULT',
        'type' => 'select',
        'proxies' => proxies.map { |p| p['name'] }
      }
    ]
    cfg['rules'] = ['MATCH,DEFAULT']
    return cfg
  end

  cfg = {
    'allow-lan' => listener_bind != '127.0.0.1',
    'bind-address' => listener_bind == '0.0.0.0' ? '*' : listener_bind,
    'mode' => 'rule',
    'log-level' => 'info',
    'ipv6' => false,
    'external-controller' => controller_listen,
    'proxies' => proxies,
    'proxy-groups' => [
      {
        'name' => 'DEFAULT',
        'type' => 'select',
        'proxies' => proxies.map { |p| p['name'] }
      }
    ],
    'rules' => ['MATCH,DEFAULT'],
    'listeners' => listeners
  }
  ensure_sub_rule(cfg, listener_rule)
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
    lines << "      - \"#{publish_bind}:#{port}:#{port}\""
  end
  lines << ''
  lines.join("\n")
end

def sqlite_quote(value)
  return 'NULL' if value.nil?

  "'#{value.to_s.gsub("'", "''")}'"
end

def import_to_sqlite(db_path, migration_file, proxies, ports)
  raise "迁移文件不存在: #{migration_file}" unless File.exist?(migration_file)

  FileUtils.mkdir_p(File.dirname(db_path))

  unless system('sqlite3', db_path, ".read #{migration_file}")
    raise '执行 SQLite 迁移失败'
  end

  now = Time.now.utc.iso8601
  sql = []
  sql << 'PRAGMA foreign_keys = ON;'
  sql << 'BEGIN IMMEDIATE;'
  sql << 'DELETE FROM node_runtime;'
  sql << 'DELETE FROM node_geo;'
  sql << 'DELETE FROM node_group_rel;'
  sql << 'DELETE FROM proxy_sessions;'
  sql << 'DELETE FROM nodes;'

  proxies.each_with_index do |proxy, idx|
    port = ports[idx]
    node_id = Digest::SHA1.hexdigest("#{proxy['name']}|#{port}")
    protocol = proxy['type']
    server = proxy['server']
    sql << "INSERT INTO nodes(id,name,port,protocol,server,enabled,created_at,updated_at) VALUES(#{sqlite_quote(node_id)},#{sqlite_quote(proxy['name'])},#{port},#{sqlite_quote(protocol)},#{sqlite_quote(server)},1,#{sqlite_quote(now)},#{sqlite_quote(now)});"
    sql << "INSERT INTO node_runtime(node_id,alive,latency_ms,last_checked_at,fail_count,last_error) VALUES(#{sqlite_quote(node_id)},0,NULL,NULL,0,NULL);"
  end

  sql << 'COMMIT;'

  tmp_sql = File.join(File.dirname(db_path), "import_#{Time.now.to_i}.sql")
  File.write(tmp_sql, sql.join("\n") + "\n")

  ok = system('sqlite3', db_path, ".read #{tmp_sql}")
  File.delete(tmp_sql) if File.exist?(tmp_sql)

  raise '写入 SQLite 数据失败' unless ok
end

raw = if options[:subscription_url]
        fetch_text(options[:subscription_url])
      else
        read_local_file(options[:subscription_file])
      end

source = load_clash_yaml(raw)
proxies = normalize_proxies(source['proxies'] || source[:proxies])
ports = allocate_ports(proxies.size, options[:port_start], options[:port_end])

base_cfg = nil
if options[:base_config]
  base_raw = read_local_file(options[:base_config])
  base_cfg = YAML.safe_load(base_raw, permitted_classes: [], aliases: true)
  raise 'base-config 解析后不是 YAML 对象' unless base_cfg.is_a?(Hash)
end

config = build_mihomo_config(
  options[:listener_bind],
  proxies,
  ports,
  base_cfg,
  listener_type: listener_type,
  listener_rule: options[:listener_rule]
)
compose = build_compose(options[:publish_bind], ports)

FileUtils.mkdir_p(options[:output_dir])

config_path = File.join(options[:output_dir], 'config.yaml')
compose_path = File.join(options[:output_dir], 'docker-compose.yml')
map_path = File.join(options[:output_dir], 'node-port-map.csv')
db_path = options[:db_path] || File.join(options[:output_dir], 'proxy.db')
migration_file = options[:migration_file] || File.expand_path('../migrations/001_init.sql', __dir__)

File.write(config_path, YAML.dump(config))
File.write(compose_path, compose)

map_lines = ['port,node']
proxies.each_with_index do |proxy, idx|
  escaped_name = proxy['name'].include?(',') ? '"' + proxy['name'].gsub('"', '""') + '"' : proxy['name']
  map_lines << "#{ports[idx]},#{escaped_name}"
end
File.write(map_path, map_lines.join("\n") + "\n")

import_to_sqlite(db_path, migration_file, proxies, ports)

puts '生成完成：'
puts "- #{config_path}"
puts "- #{compose_path}"
puts "- #{map_path}"
puts "- #{db_path}"
puts "节点数量：#{proxies.size}"
puts "端口范围：#{ports.min}-#{ports.max}"
