import {message} from "antd";
import {Terminal} from "xterm";
import {FitAddon} from "xterm-addon-fit";
import {WebLinksAddon} from "xterm-addon-web-links";
import {SearchAddon} from "xterm-addon-search";
import debounce from 'lodash/debounce';
import wcwidth from 'wcwidth';
import i18n from "../../locale/locale";
import {
	decrypt, encrypt, genRandHex, getBaseURL,
	hex2ua, str2hex, str2ua, translate,
	ua2hex, ua2str
} from "../../utils/utils";
const Zmodem = require("../../vendors/zmodem.js/zmodem");


export default function createSession(el, device, options, cb) {
	const os = device.os;
	let zsentry = null, zsession = null, ws = null, termEv = null;
	let ctrl = false, conn = false, connecting = false, size = '';
	let buffer = {content: '', output: ''};
	let secret = hex2ua(genRandHex(32));
	const fit = new FitAddon(), search = new SearchAddon();
	const term = new Terminal({convertEol: true, allowProposedApi: true, cursorBlink: true, scrollback: 5000, ...options});
	[fit, search, new WebLinksAddon()].forEach(a => term.loadAddon(a));
	term.open(el);

	function initialize(ev) {
		ev?.dispose();
		buffer = {content: '', output: ''};
		let termEv = null;
		// Windows doesn't support pty, so we still use traditional way.
		// And we need to handle arrow events manually.
		if (os === 'windows') {
			termEv = term.onData(onWindowsInput(buffer));
		} else {
			initZmodem();
			termEv = term.onData(onUnixOSInput(buffer));
		}

		cb.status('connecting');
		connecting = true;
		ws = new WebSocket(getBaseURL(true, `api/device/terminal?device=${device.id}&secret=${ua2hex(secret)}`));
		ws.binaryType = 'arraybuffer';
		ws.onopen = () => {
			conn = true;
			connecting = false;
			cb.status('online');
			sendSize();
		}
		ws.onmessage = (e) => {
			onWsMessage(e.data, buffer);
		}
		ws.onclose = (e) => {
			connecting = false;
			cb.status('offline');
			if (conn) {
				conn = false;
				term.write(`\n${i18n.t('COMMON.DISCONNECTED')}\n`);
				secret = hex2ua(genRandHex(32));
				if (zsession !== null) {
					zsession._last_header_name = 'ZRINIT';
					zsession.close();
					zsession = null;
				}
			}
		}
		ws.onerror = (e) => {
			console.error(e);
			if (conn) {
				conn = false;
				term.write(`\n${i18n.t('COMMON.DISCONNECTED')}\n`);
				secret = hex2ua(genRandHex(32));
				if (zsession !== null) {
					zsession._last_header_name = 'ZRINIT';
					zsession.close();
					zsession = null;
				}
			} else {
				term.write(`\n${i18n.t('COMMON.CONNECTION_FAILED')}\n`);
			}
		}
		return termEv;
	}
	function onWsMessage(data) {
		data = new Uint8Array(data);
		if (data[0] === 34 && data[1] === 22 && data[2] === 19 && data[3] === 17 && data[4] === 21 && data[5] === 0) {
			data = data.slice(8);
			if (zsentry === null) {
				onOutput(ua2str(data));
			} else {
				try {
					zsentry.consume(data);
				} catch (e) {
					console.error(e);
				}
			}
		} else {
			data = decrypt(data, secret);
			try {
				data = JSON.parse(data);
			} catch (_) {}
			if (conn) {
				if (data?.act === 'TERMINAL_OUTPUT') {
					data = hex2ua(data?.data?.output);
					if (os !== 'windows' && zsentry === null) return term.write(data);
					if (zsentry === null) {
						onOutput(ua2str(data));
					} else {
						try {
							zsentry.consume(data);
						} catch (e) {
							console.error(e);
						}
					}
					return;
				}
				if (data?.act === 'WARN') {
					message.warn(data.msg ? translate(data.msg) : i18n.t('COMMON.UNKNOWN_ERROR'));
					return;
				}
				if (data?.act === 'QUIT') {
					message.warn(data.msg ? translate(data.msg) : i18n.t('COMMON.UNKNOWN_ERROR'));
					ws.close();
					return;
				}
			}
		}
	}
	function onOutput(data) {
		if (buffer.output.length > 0) {
			data = buffer.output + data;
			buffer.output = '';
		}
		if (buffer.content) {
			if (data.length < buffer.content.length && buffer.content.startsWith(data)) {
				buffer.output = data;
				return;
			}
			if (data.startsWith(buffer.content)) data = data.substring(buffer.content.length);
			buffer.content = '';
		}
		term.write(data);
	}

	function onWindowsInput(buffer) {
		let cmd = '';
		let index = 0;
		let cursor = 0;
		let history = [];
		let tempCmd = '';
		let tempCursor = 0;
		return function handle(e) {
			if (e.length > 1 && e[0] !== '\x1B' && /[\r\n]/.test(e)) {
				e.split(/(\r\n|\r|\n)/).filter(Boolean).forEach(p => handle(/^[\r\n]/.test(p) ? '\r' : p));
				return;
			}
			if (!conn) {
				if (connecting) return;
				if (e === '\r' || e === '\n' || e === ' ') {
					term.write(`\n${i18n.t('COMMON.RECONNECTING')}\n`);
					termEv = initialize(termEv);
				}
				return;
			}
			switch (e) {
				case '\x1B\x5B\x41': // up arrow.
					if (index > 0 && index <= history.length) {
						if (index === history.length) {
							tempCmd = cmd;
							tempCursor = cursor;
						}
						index--;
						clearTerm();
						cmd = history[index];
						cursor = cmd.length;
						term.write(cmd);
					}
					break;
				case '\x1B\x5B\x42': // down arrow.
					if (index + 1 < history.length) {
						index++;
						clearTerm();
						cmd = history[index];
						cursor = cmd.length;
						term.write(cmd);
					} else if (index + 1 <= history.length) {
						clearTerm();
						index++;
						cmd = tempCmd;
						cursor = tempCursor;
						term.write(cmd);
						term.write('\x1B\x5B\x44'.repeat(wcwidth(cmd.substring(cursor))));
						tempCmd = '';
						tempCursor = 0;
					}
					break;
				case '\x1B\x5B\x43': // right arrow.
					if (cursor < cmd.length) {
						term.write('\x1B\x5B\x43'.repeat(wcwidth(cmd[cursor])));
						cursor++;
					}
					break;
				case '\x1B\x5B\x44': // left arrow.
					if (cursor > 0) {
						term.write('\x1B\x5B\x44'.repeat(wcwidth(cmd[cursor - 1])));
						cursor--;
					}
					break;
				case '\r':
				case '\n':
					if (cmd === 'clear' || cmd === 'cls') {
						clearTerm();
						term.clear();
					} else {
						term.write('\n');
						sendWindowsInput(cmd + '\n');
						buffer.content = cmd + '\n';
					}
					if (cmd.length > 0) history.push(cmd);
					cursor = 0;
					cmd = '';
					if (history.length > 128) {
						history = history.slice(history.length - 128);
					}
					tempCmd = '';
					tempCursor = 0;
					index = history.length;
					break;
				case '\x7F': // backspace.
					if (cmd.length > 0 && cursor > 0) {
						cursor--;
						let charWidth = wcwidth(cmd[cursor]);
						let before = cmd.substring(0, cursor);
						let after = cmd.substring(cursor + 1);
						cmd = before + after;
						term.write('\b'.repeat(charWidth));
						term.write(after + ' '.repeat(charWidth));
						term.write('\x1B\x5B\x44'.repeat(wcwidth(after) + charWidth));
					}
					break;
				default:
					if (e >= ' ') {
						if (cursor < cmd.length) {
							let before = cmd.substring(0, cursor);
							let after = cmd.substring(cursor);
							cmd = before + e + after;
							term.write(e + after);
							term.write('\x1B\x5B\x44'.repeat(wcwidth(after)));
						} else {
							cmd += e;
							term.write(e);
						}
						cursor += e.length;
					}
			}
		};

		function clearTerm() {
			let before = cmd.substring(0, cursor);
			let after = cmd.substring(cursor);
			term.write('\b'.repeat(wcwidth(before)));
			term.write(' '.repeat(wcwidth(cmd)));
			term.write('\b'.repeat(wcwidth(cmd)));
		}
	}
	function onUnixOSInput(_) {
		return function (e) {
			if (!conn) {
				if (connecting) return;
				if (e === '\r' || e === ' ') {
					term.write(`\n${i18n.t('COMMON.RECONNECTING')}\n`);
					termEv = initialize(termEv);
				}
				return;
			}
			sendUnixOSInput(e);
		};
	}
	function initZmodem() {
		const clear = () => {
			if (!zsession) return;
			cb.fileSelect(false);
			zsession._last_header_name = 'ZRINIT';
			zsession.close();
			zsession = null;
		};
		zsentry = new Zmodem.Sentry({
			on_retract: () => {},
			on_detect: detection => {
				if (zsession !== null) {
					clear();
				}
				zsession = detection.confirm();
				if (zsession.type === 'send') {
					uploadFile().catch(console.warn);
				} else {
					downloadFile().catch(console.warn);
				}
			},
			to_terminal: data => {
				os === 'windows' ? onOutput(ua2str(new Uint8Array(data))) : term.write(new Uint8Array(data));
			},
			sender: data => {
				sendData(new Uint8Array(data), true);
			}
		});

		function uploadFile() {
			return new Promise((resolve, reject) => {
				let uploader = document.createElement('input');
				uploader.type = 'file';
				let timer;
				let hasFile = false;
				uploader.onchange = e => {
					cb.fileSelect(false);
					if (zsession === null) {
						e.target.value = null;
						message.warn(i18n.t('TERMINAL.ZMODEM_UPLOADER_CALL_TIMEOUT'));
						return;
					}
					let file = e.target.files[0];
					if (file === undefined) {
						term.write("\n" + i18n.t('TERMINAL.ZMODEM_UPLOADER_NO_FILE') + "\n");
						clear();
						reject('NO_FILE_SELECTED');
						return;
					}
					hasFile = true;
					clearTimeout(timer);
					e.target.value = null;
					term.write("\n" + file.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_START') + "\n");
					Zmodem.Browser.send_files(zsession, [file], {
						on_offer_response: (file, xfer) => {
							if (!xfer) {
								term.write(file.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_REJECTED') + "\n");
								reject('TRANSFER_REJECTED');
							}
						},
						on_file_complete: () => {
							term.write(file.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_SUCCESS') + "\n");
							resolve();
						}
					}).catch(e => {
						console.error(e);
						term.write(file.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_FAILED') + "\n");
						reject(e);
					}).finally(() => {
						clear();
					});
				};
				term.write("\n" + i18n.t('TERMINAL.ZMODEM_UPLOADER_TIP'));
				term.write("\n" + i18n.t('TERMINAL.ZMODEM_UPLOADER_WARNING') + "\n");
				cb.fileSelect(() => {
					uploader.click();
				});
				uploader.click();
				timer = setTimeout(() => {
					if (!hasFile) {
						term.write("\n" + i18n.t('TERMINAL.ZMODEM_UPLOADER_CALL_TIMEOUT') + "\n");
						clear();
						reject('UPLOADER_CALL_TIMEOUT');
					}
				}, 60000);
			});
		}
		function downloadFile() {
			return new Promise((resolve, reject) => {
				let resolved = false;
				let rejected = false;
				zsession.on('offer', xfer => {
					let detail = xfer.get_details();
					if (detail.size > 16 * 1024 * 1024) {
						xfer.skip();
						term.write("\n" + detail.name + "\t" + i18n.t('TERMINAL.ZMODEM_FILE_TOO_LARGE') + "\n");
					} else {
						let filename = detail.name;
						let content = [];
						xfer.on('input', data => {
							content.push(new Uint8Array(data));
						});
						xfer.accept().then(() => {
							Zmodem.Browser.save_to_disk(content, filename);
							term.write("\n" + detail.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_SUCCESS') + "\n");
							resolved = true;
							resolve();
						}).catch(e => {
							console.error(e);
							term.write("\n" + detail.name + "\t" + i18n.t('TERMINAL.ZMODEM_TRANSFER_FAILED') + "\n");
							rejected = true;
							reject();
						});
					}
				});
				zsession.on('session_end', () => {
					zsession = null;
					if (!resolved && !rejected) {
						reject();
					}
				});
				zsession.start();
			});
		}
	}

	function sendWindowsInput(input) {
		if (conn) {
			sendData({
				act: 'TERMINAL_INPUT',
				data: {
					input: str2hex(input)
				}
			});
		}
	}
	function sendUnixOSInput(input) {
		if (conn) {
			if (ctrl && input.length === 1) {
				let charCode = input.charCodeAt(0);
				if (charCode >= 0x61 && charCode <= 0x7A) {
					charCode -= 0x60;
					ctrl = false;
					cb.ctrl(false);
				} else if (charCode >= 0x40 && charCode <= 0x5F) {
					charCode -= 0x40;
					ctrl = false;
					cb.ctrl(false);
				}
				input = String.fromCharCode(charCode);
			}
			(input.match(/[\s\S]{1,8000}/gu) || []).forEach(sendWindowsInput);
		}
	}
	function sendData(data, raw) {
		if (conn) {
			if (raw && data.length > 65535) {
				for (let i = 0; i < data.length; i += 65535) sendData(data.slice(i, i + 65535), true);
				return;
			}
			let body = raw ? data : encrypt(str2ua(JSON.stringify(data)), secret);
			let buffer = new Uint8Array(body.length + 8);
			buffer.set(new Uint8Array([34, 22, 19, 17, 21, raw ? 0 : 1]), 0);
			buffer.set(new Uint8Array([body.length >> 8, body.length & 0xFF]), 6);
			buffer.set(body, 8);
			ws.send(buffer);
		}
	}

	function sendSize() {
		sendData({act: 'TERMINAL_RESIZE', data: {cols: term.cols, rows: term.rows}});
	}
	function resize() {
		if (!el.clientHeight) return; // hidden tab
		fit.fit();
		const next = `${term.cols}x${term.rows}`;
		if (next !== size) {
			size = next;
			sendSize();
		}
	}
	const observer = new ResizeObserver(debounce(resize, 70));
	observer.observe(el);
	const ticker = setInterval(() => sendData({act: 'PING'}), 10000);
	resize();
	termEv = initialize(null);

	return {
		term, search, resize,
		setCtrl: v => { ctrl = v && conn; cb.ctrl(ctrl); },
		sendKey: k => os !== 'windows' && sendUnixOSInput(k),
		reconnect: () => {
			if (conn || connecting) return;
			term.write(`\n${i18n.t('COMMON.RECONNECTING')}\n`);
			termEv = initialize(termEv);
		},
		dispose: () => {
			clearInterval(ticker);
			observer.disconnect();
			if (zsession) {
				zsession._last_header_name = 'ZRINIT';
				zsession.close();
				zsession = null;
			}
			sendData({act: 'TERMINAL_KILL'});
			if (ws) {
				ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
				ws.close();
			}
			conn = false;
			termEv?.dispose();
			term.dispose();
		}
	};
}
