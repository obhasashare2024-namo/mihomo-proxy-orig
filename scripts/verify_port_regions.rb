#!/usr/bin/env ruby
# frozen_string_literal: true

require 'csv'
require 'json'
require 'open3'
require 'time'

MAP_PATH = 'generated/node-port-map.csv'
OUT_CSV = 'generated/port-region-report.csv'
OUT_MD = 'generated/port-region-report.md'

unless File.exist?(MAP_PATH)
  warn "missing mapping file: #{MAP_PATH}"
  exit 1
end

rows = CSV.read(MAP_PATH, headers: true, encoding: 'bom|utf-8')
records = []

def infer_region_from_name(name)
  code_map = {
    'US' => '美国', 'HK' => '香港', 'JP' => '日本', 'SG' => '新加坡',
    'DE' => '德国', 'NL' => '荷兰', 'IN' => '印度', 'TR' => '土耳其',
    'SE' => '瑞典', 'RU' => '俄罗斯', 'GB' => '英国', 'CA' => '加拿大',
    'AE' => '阿联酋', 'AU' => '澳大利亚', 'KR' => '韩国', 'TW' => '台湾'
  }
  return '香港' if name.include?('香港')
  return '日本' if name.include?('日本')
  return '新加坡' if name.include?('新加坡')
  return '美国' if name.include?('美国')
  return '台湾' if name.include?('台湾')
  return '韩国' if name.include?('韩国')
  return '美国' if name.include?('🇺🇸')
  return '香港' if name.include?('🇭🇰')
  return '日本' if name.include?('🇯🇵')
  return '新加坡' if name.include?('🇸🇬')
  return '德国' if name.include?('🇩🇪')
  return '荷兰' if name.include?('🇳🇱')
  return '印度' if name.include?('🇮🇳')
  return '土耳其' if name.include?('🇹🇷')
  return '瑞典' if name.include?('🇸🇪')
  return '俄罗斯' if name.include?('🇷🇺')
  return '英国' if name.include?('🇬🇧')
  return '加拿大' if name.include?('🇨🇦')
  return '阿联酋' if name.include?('🇦🇪')
  return '澳大利亚' if name.include?('🇦🇺')
  if (m = name.match(/\b([A-Z]{2})-/))
    return code_map[m[1]] if code_map.key?(m[1])
  end
  return '元信息/非地区节点' if name.include?('流量') || name.include?('重置') || name.include?('到期') || name.include?('建议')

  '未知'
end

rows.each do |row|
  port = row['port'].to_i
  node = row['node'].to_s

  env = {
    'ALL_PROXY' => nil,
    'all_proxy' => nil,
    'HTTP_PROXY' => nil,
    'HTTPS_PROXY' => nil,
    'http_proxy' => nil,
    'https_proxy' => nil
  }

  cmd = [
    'curl', '-sS', '--max-time', '12',
    '--proxy', "socks5h://127.0.0.1:#{port}",
    'https://ipinfo.io/json'
  ]

  stdout, stderr, status = Open3.capture3(env, *cmd)

  rec = {
    'port' => port,
    'node' => node,
    'status' => 'FAIL',
    'region_label' => infer_region_from_name(node),
    'ip' => nil,
    'country' => nil,
    'region' => nil,
    'city' => nil,
    'org' => nil,
    'timezone' => nil,
    'error' => nil
  }

  if status.success?
    begin
      obj = JSON.parse(stdout)
      rec['status'] = 'OK'
      rec['ip'] = obj['ip']
      rec['country'] = obj['country']
      rec['region'] = obj['region']
      rec['city'] = obj['city']
      rec['org'] = obj['org']
      rec['timezone'] = obj['timezone']
    rescue JSON::ParserError
      rec['error'] = 'invalid_json'
    end
  else
    rec['error'] = stderr.strip.empty? ? "exit_#{status.exitstatus}" : stderr.strip
  end

  records << rec
end

records.sort_by! { |x| x['port'] }

CSV.open(OUT_CSV, 'w') do |csv|
  csv << %w[port node status region_label ip country region city org timezone error]
  records.each do |r|
    csv << [
      r['port'], r['node'], r['status'], r['region_label'], r['ip'], r['country'], r['region'], r['city'], r['org'], r['timezone'], r['error']
    ]
  end
end

ok = records.count { |r| r['status'] == 'OK' }
fail = records.size - ok
country_stats = records.select { |r| r['status'] == 'OK' }.group_by { |r| r['country'] || 'UNKNOWN' }
                     .transform_values(&:size)
                     .sort_by { |k, v| [-v, k] }
error_stats = records.select { |r| r['status'] != 'OK' }
                    .group_by { |r| r['error'] || 'unknown_error' }
                    .transform_values(&:size)
                    .sort_by { |k, v| [-v, k] }

generated_at = Time.now.utc.iso8601

File.open(OUT_MD, 'w') do |f|
  f.puts "# 端口区域验证报告"
  f.puts
  f.puts "- 生成时间(UTC): #{generated_at}"
  f.puts "- 说明: 本次验证已清除 `ALL_PROXY/HTTP_PROXY/HTTPS_PROXY` 等环境变量，不受 `127.0.0.1:7890` 影响。"
  f.puts "- 总端口数: #{records.size}"
  f.puts "- 成功: #{ok}"
  f.puts "- 失败: #{fail}"
  f.puts
  f.puts "## 国家分布"
  f.puts
  if country_stats.empty?
    f.puts "无成功记录。"
  else
    country_stats.each do |country, count|
      f.puts "- #{country}: #{count}"
    end
  end
  f.puts
  f.puts "## 失败原因统计"
  f.puts
  if error_stats.empty?
    f.puts "无失败记录。"
  else
    error_stats.each do |err, count|
      f.puts "- #{err}: #{count}"
    end
  end
  f.puts
  f.puts "## 明细"
  f.puts
  f.puts "| 端口 | 节点 | 状态 | 节点标注区域 | 出口IP | 国家 | 区域 | 城市 | 运营商 | 时区 | 错误 |"
  f.puts "|---|---|---|---|---|---|---|---|---|---|---|"
  records.each do |r|
    vals = [
      r['port'], r['node'], r['status'], r['region_label'], r['ip'], r['country'], r['region'], r['city'], r['org'], r['timezone'], r['error']
    ].map { |x| x.to_s.gsub('|', '\\|') }
    f.puts "| #{vals.join(' | ')} |"
  end
end

puts "done"
puts OUT_CSV
puts OUT_MD
puts "ok=#{ok} fail=#{fail}"
