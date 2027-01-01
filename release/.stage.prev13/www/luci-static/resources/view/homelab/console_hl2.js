'use strict';
'require view';

var STYLE = [
	'h2.hlx-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:.75em;max-width:1400px;box-sizing:border-box}' +
	'.hlx-h2-left{display:flex;flex-wrap:wrap;align-items:center;gap:.75em;min-width:0}' +
	'.hlx-descr{font-size:.875rem;font-weight:400;opacity:.7;line-height:1.4}' +
	'.hlx-descr a{margin-left:.4em}' +
	'.hlx-wrap{max-width:1400px;box-sizing:border-box}' +
	'.hlx-grid{display:grid;grid-template-columns:minmax(0,760px);gap:16px;margin-top:12px}' +
	'@media (max-width:900px){.hlx-grid{grid-template-columns:1fr}}' +
	'.hlx-card{border:1px solid var(--border-color-high,rgba(127,127,127,.25));border-radius:12px;padding:16px 18px;background:var(--background-color-high,#fff);color:var(--text-color-high,#1f2328);box-shadow:0 2px 12px rgba(0,0,0,.06)}' +
	'.hlx-card h3{margin:0 0 12px;padding:0 0 10px;background:none;border:0;border-bottom:1px solid var(--border-color-high,rgba(127,127,127,.22));border-radius:0;box-shadow:none;font-size:1.05em;font-weight:600;display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:.75em}' +
	'.hlx-pill{display:inline-flex;align-items:center;gap:.35em;padding:.15em .65em;border-radius:999px;font-size:.8rem;font-weight:500;border:1px solid currentColor;white-space:nowrap}' +
	'.hlx-pill-wait{color:#9a7b1a}.hlx-pill-on{color:#2e9e4f}.hlx-pill-off{color:#c0392b}' +
	'.hlx-ver{margin-left:auto;font-size:.85em;font-weight:600;opacity:.75}' +
	'.hlx-desc{margin:0 0 14px;font-size:.9rem;line-height:1.65;color:var(--text-color-high,#1f2328);opacity:.78}' +
	'.hlx-actions{display:flex;flex-wrap:wrap;align-items:center;gap:10px}' +
	'.hlx-btn{display:inline-flex;align-items:center;gap:.4em;padding:.55em 1.15em;border-radius:8px;background:#0b57d0;color:#fff !important;font-weight:600;font-size:.9rem;line-height:1.4;text-decoration:none;border:1px solid #0b57d0;box-shadow:0 1px 2px rgba(0,0,0,.12);white-space:nowrap}' +
	'.hlx-btn:hover{background:#0a4cb8;color:#fff !important;text-decoration:none}' +
	'.hlx-btn-ghost{background:transparent;color:var(--text-color-high,#1f2328) !important;border-color:var(--border-color-high,rgba(127,127,127,.45));box-shadow:none}' +
	'.hlx-btn-ghost:hover{background:rgba(127,127,127,.12);color:var(--text-color-high,#1f2328) !important}' +
	'.hlx-btn-sm{padding:.35em .85em;font-size:.85rem}'
].join('');

return view.extend({
	render: function() {
		var host = (window.location && window.location.hostname) || 'homelab.lan';
		var httpsUrl = 'https://' + host + '/hl';
		var httpUrl = 'http://' + host + '/hl';

		var statusPill = E('span', { 'class': 'hlx-pill hlx-pill-wait', 'id': 'hlx-status' }, '检测中…');
		var versionText = E('span', { 'class': 'hlx-ver', 'id': 'hlx-ver' }, '');

		window.setTimeout(function() {
			fetch('/api/v1/health', { credentials: 'same-origin', cache: 'no-store' })
				.then(function(r) { return r.json(); })
				.then(function(d) {
					var ok = d && d.ok;
					statusPill.textContent = ok ? '运行中' : '异常';
					statusPill.className = 'hlx-pill ' + (ok ? 'hlx-pill-on' : 'hlx-pill-off');
					if (d && d.version) versionText.textContent = 'v' + d.version;
				})
				.catch(function() {
					statusPill.textContent = '无法连接';
					statusPill.className = 'hlx-pill hlx-pill-off';
				});
		}, 0);

		function makeOpenBtn() {
			return E('a', {
				'href': httpsUrl, 'target': '_blank', 'rel': 'noopener noreferrer',
				'class': 'hlx-btn'
			}, '打开控制台 ↗');
		}

		var consoleCard = E('div', { 'class': 'hlx-card' }, [
			E('h3', {}, [
				E('div', { 'class': 'hlx-h2-left' }, [
					E('span', {}, 'HomeLab OS 控制台'),
					statusPill
				]),
				versionText
			]),
			E('p', { 'class': 'hlx-desc' },
				'HomeLab OS 网关控制台提供网络概览、拓扑、终端与无线、代理与分流策略、连接日志和网关设置等完整管理功能。'),
			E('div', { 'class': 'hlx-actions' }, [
				makeOpenBtn(),
				E('a', {
					'href': httpUrl, 'target': '_blank', 'rel': 'noopener noreferrer',
					'class': 'hlx-btn hlx-btn-ghost'
				}, 'HTTP 备用入口 ↗')
			])
		]);

		return E('div', {}, [
			E('style', {}, STYLE),
			E('h2', { 'class': 'hlx-head' }, [
				E('div', { 'class': 'hlx-h2-left' }, [
					E('span', {}, 'HomeLab OS'),
					E('span', { 'class': 'hlx-descr' }, [
						'完整管理请到 HomeLab OS 控制台：',
						E('a', { 'href': httpsUrl, 'target': '_blank', 'rel': 'noopener noreferrer' }, httpsUrl)
					])
				])
			]),
			E('div', { 'class': 'hlx-wrap' }, [
				E('div', { 'class': 'hlx-grid' }, [ consoleCard ])
			])
		]);
	},
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
