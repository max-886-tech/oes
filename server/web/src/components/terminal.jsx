import React, {useEffect, useRef, useState} from "react";
import "xterm/css/xterm.css";
import i18n from "../../locale/locale";
import DraggableModal from "../modal";
import createSession from "./session";

const scheme = (background, foreground, c) => {
	const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'];
	const theme = {background, foreground, cursor: foreground, selectionBackground: '#ffffff40', selection: '#ffffff40'};
	c.split(' ').forEach((v, i) => {
		theme[i < 8 ? names[i] : 'bright' + names[i - 8][0].toUpperCase() + names[i - 8].slice(1)] = '#' + v;
	});
	return theme;
};
const THEMES = {
	'Campbell': scheme('#0c0c0c', '#cccccc', '0c0c0c c50f1f 13a10e c19c00 0037da 881798 3a96dd cccccc 767676 e74856 16c60c f9f1a5 3b78ff b4009e 61d6d6 f2f2f2'),
	'One Half Dark': scheme('#282c34', '#dcdfe4', '282c34 e06c75 98c379 e5c07b 61afef c678dd 56b6c2 dcdfe4 5a6374 e06c75 98c379 e5c07b 61afef c678dd 56b6c2 dcdfe4'),
	'Solarized Dark': scheme('#002b36', '#839496', '073642 dc322f 859900 b58900 268bd2 d33682 2aa198 eee8d5 586e75 cb4b16 586e75 657b83 839496 6c71c4 93a1a1 fdf6e3'),
};

const KEYS = [
	['Home', '\x1B[1~'], ['Insert', '\x1B[2~'], ['Delete', '\x1B[3~'], ['End', '\x1B[4~'], ['PgUp', '\x1B[5~'], ['PgDn', '\x1B[6~'],
	...['OP', 'OQ', 'OR', 'OS', '[15~', '[17~', '[18~', '[19~', '[20~', '[21~', '[23~', '[24~'].map((k, i) => ['F' + (i + 1), '\x1B' + k]),
];

const load = () => {
	try {
		return JSON.parse(localStorage.getItem('terminal-prefs')) || {};
	} catch (_) {
		return {};
	}
};
const set = (term, key, value) => term.setOption ? term.setOption(key, value) : (term.options[key] = value);
const copy = term => navigator.clipboard?.writeText(term.getSelection());

function Pane({device, active, prefs, register, update, shortcut}) {
	const el = useRef(null);
	const session = useRef(null);
	const theme = THEMES[prefs.theme];

	useEffect(() => {
		const s = createSession(el.current, device, {
			theme, fontSize: prefs.fontSize, fontFamily: '"Cascadia Mono", Consolas, Hack, monospace'
		}, {
			status: status => update({status}),
			ctrl: ctrl => update({ctrl}),
			fileSelect: pick => update({pick}),
		});
		session.current = s;
		register(s);
		s.term.onTitleChange(title => update({title}));
		s.term.attachCustomKeyEventHandler(e => {
			if (e.type !== 'keydown') return true;
			const k = e.key.toLowerCase();
			if (e.ctrlKey && k === 'c' && (e.shiftKey || s.term.hasSelection())) {
				e.preventDefault();
				copy(s.term);
				s.term.clearSelection();
				return false;
			}
			if (e.ctrlKey && e.shiftKey && k === 'v') return false; // browser pastes
			return !shortcut.current(e);
		});
		return () => {
			register(null);
			s.dispose();
		};
	}, []);

	useEffect(() => {
		const s = session.current;
		set(s.term, 'theme', theme);
		set(s.term, 'fontSize', prefs.fontSize);
		if (active) {
			s.resize();
			s.term.focus();
		}
	}, [active, prefs]);

	function onContextMenu(e) {
		const {term} = session.current;
		if (!navigator.clipboard) return; // plain http: keep the browser menu
		e.preventDefault();
		if (term.hasSelection()) {
			copy(term);
			term.clearSelection();
		} else {
			navigator.clipboard.readText().then(t => term.paste(t)).catch(console.warn);
		}
	}

	return <div className="wt-pane" style={{display: active ? 'block' : 'none'}} ref={el} onContextMenu={onContextMenu}/>;
}

function Workspace({device}) {
	const nextId = useRef(2);
	const sessions = useRef({});
	const root = useRef(null);
	const shortcut = useRef(() => false);
	const [tabs, setTabs] = useState([{id: 1}]);
	const [active, setActive] = useState(1);
	const [query, setQuery] = useState(null);
	const [prefs, setPrefs] = useState(() => {
		const p = {theme: 'Campbell', fontSize: 15, ...load()};
		return THEMES[p.theme] ? p : {...p, theme: 'Campbell'};
	});

	const tab = tabs.find(t => t.id === active) || tabs[0];
	const current = () => sessions.current[active];
	const update = (id, patch) => setTabs(list => list.map(t => t.id === id ? {...t, ...patch} : t));
	const changePrefs = patch => setPrefs(p => {
		const next = {...p, ...patch};
		try {
			localStorage.setItem('terminal-prefs', JSON.stringify(next));
		} catch (_) {}
		return next;
	});
	const zoom = d => changePrefs({fontSize: d ? Math.min(28, Math.max(10, prefs.fontSize + d)) : 15});

	function addTab() {
		const id = nextId.current++;
		setTabs(list => [...list, {id}]);
		setActive(id);
	}
	function closeTab(id) {
		if (tabs.length === 1) return;
		const i = tabs.findIndex(t => t.id === id);
		const rest = tabs.filter(t => t.id !== id);
		setTabs(rest);
		if (id === active) setActive(rest[Math.max(0, i - 1)].id);
	}
	function rename(t) {
		const name = window.prompt('Tab name', t.name || '');
		if (name !== null) update(t.id, {name});
	}
	function find(text, back) {
		setQuery(text);
		current()?.search[back ? 'findPrevious' : 'findNext'](text);
	}
	function closeSearch() {
		setQuery(null);
		current()?.term.focus();
	}
	function save() {
		const {term} = current();
		term.selectAll();
		const url = URL.createObjectURL(new Blob([term.getSelection()], {type: 'text/plain'}));
		term.clearSelection();
		const a = document.createElement('a');
		a.href = url;
		a.download = `terminal-${Date.now()}.txt`;
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
	}
	const fullscreen = () => document.fullscreenElement ? document.exitFullscreen() : root.current.requestFullscreen();

	// Browsers reserve Ctrl+Shift+T and W, so tabs use Alt+Shift.
	shortcut.current = e => {
		let run;
		if (e.altKey && e.shiftKey && e.code === 'KeyT') run = addTab;
		else if (e.altKey && e.shiftKey && e.code === 'KeyW') run = () => closeTab(active);
		else if (e.ctrlKey && e.shiftKey && e.code === 'KeyF') run = () => setQuery('');
		else if (e.ctrlKey && (e.key === '=' || e.key === '+')) run = () => zoom(1);
		else if (e.ctrlKey && e.key === '-') run = () => zoom(-1);
		else if (e.ctrlKey && e.key === '0') run = () => zoom(0);
		if (!run) return false;
		e.preventDefault();
		run();
		return true;
	};

	const button = (label, title, onClick, extra) =>
		<button type="button" className={extra} title={title} aria-label={title} onClick={onClick}>{label}</button>;

	return (
		<div className="wt" ref={root} onKeyDown={e => e.stopPropagation()}>
			<div className="wt-tabs">
				{tabs.map(t => (
					<div key={t.id} className={'wt-tab' + (t.id === active ? ' on' : '')} style={t.id === active ? {background: THEMES[prefs.theme].background} : null}>
						<span className={'wt-dot ' + t.status} title={t.status}/>
						<button type="button" className="wt-name" onClick={() => setActive(t.id)} onDoubleClick={() => rename(t)}>
							{t.name || t.title || `${device.os} ${t.id}`}
						</button>
						{tabs.length > 1 && button('×', 'Close tab (Alt+Shift+W)', () => closeTab(t.id))}
					</div>
				))}
				{button('+', 'New tab (Alt+Shift+T)', addTab)}
			</div>
			<div className="wt-bar">
				{button('Find', 'Find (Ctrl+Shift+F)', () => setQuery(''))}
				{button('Clear', 'Clear scrollback', () => current().term.clear())}
				{button('Save', 'Save output to a file', save)}
				{button('A−', 'Smaller text', () => zoom(-1))}
				{button('A+', 'Larger text', () => zoom(1))}
				<select aria-label="Color scheme" value={prefs.theme} onChange={e => changePrefs({theme: e.target.value})}>
					{Object.keys(THEMES).map(n => <option key={n}>{n}</option>)}
				</select>
				{button('Full screen', 'Toggle full screen', fullscreen)}
				{tab.status === 'offline' && button('Reconnect', 'Reconnect', () => current().reconnect())}
				{tab.pick && button('Choose file', 'Choose file to upload', () => tab.pick())}
			</div>
			{device.os !== 'windows' && (
				<div className="wt-bar">
					{button('Ctrl', 'Sticky Ctrl', () => { current().setCtrl(!tab.ctrl); current().term.focus(); }, tab.ctrl ? 'on' : '')}
					{[['Esc', '\x1B'], ['Tab', '\t'], ['↑', '\x1B[A'], ['↓', '\x1B[B'], ['←', '\x1B[D'], ['→', '\x1B[C']].map(([l, k]) =>
						<React.Fragment key={l}>{button(l, l, () => { current().sendKey(k); current().term.focus(); })}</React.Fragment>)}
					<select aria-label={i18n.t('TERMINAL.SPECIAL_KEYS')} value="" onChange={e => { current().sendKey(KEYS[e.target.value][1]); current().term.focus(); }}>
						<option value="" disabled>More keys</option>
						{KEYS.map(([l], i) => <option key={l} value={i}>{l}</option>)}
					</select>
				</div>
			)}
			<div className="wt-body" style={{background: THEMES[prefs.theme].background}}>
				{query !== null && (
					<div className="wt-find">
						<input autoFocus placeholder="Find" value={query} onChange={e => find(e.target.value)}
							onKeyDown={e => {
								if (e.key === 'Enter') find(query, e.shiftKey);
								if (e.key === 'Escape') closeSearch();
							}}/>
						{button('↑', 'Previous match', () => find(query, true))}
						{button('↓', 'Next match', () => find(query))}
						{button('×', 'Close search', closeSearch)}
					</div>
				)}
				{tabs.map(t => (
					<Pane key={t.id} device={device} active={t.id === active} prefs={prefs} shortcut={shortcut}
						register={s => s ? (sessions.current[t.id] = s) : delete sessions.current[t.id]}
						update={patch => update(t.id, patch)}/>
				))}
			</div>
		</div>
	);
}

function TerminalModal(props) {
	return (
		<DraggableModal
			draggable={true}
			maskClosable={false}
			keyboard={false}
			modalTitle={i18n.t('TERMINAL.TITLE')}
			open={props.open}
			onCancel={props.onCancel}
			bodyStyle={{padding: 0}}
			destroyOnClose={true}
			footer={null}
			width={960}
		>
			{props.open && <Workspace key={props.device.id} device={props.device}/>}
		</DraggableModal>
	);
}

export default TerminalModal;
