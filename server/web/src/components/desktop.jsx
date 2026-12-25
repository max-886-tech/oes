import React, {
	useCallback,
	useEffect,
	useState
} from 'react';

import {
	encrypt,
	decrypt,
	formatSize,
	genRandHex,
	getBaseURL,
	translate,
	str2ua,
	hex2ua,
	ua2hex
} from "../../utils/utils";

import i18n from "../../locale/locale";
import DraggableModal from "../modal";

import { Button, message } from "antd";

import {
	FullscreenOutlined,
	ReloadOutlined,
	CameraOutlined,
	UpOutlined,
	DownOutlined
} from "@ant-design/icons";

let ws = null;
let ctx = null;
let conn = false;
let canvas = null;
let secret = null;
let ticker = 0;
let frames = 0;
let bytes = 0;
let ticks = 0;
let paint = Promise.resolve();
let lastMove = 0;

let title = i18n.t('DESKTOP.TITLE');

const desktopStyles = `

	.desktop-viewer {
		position: relative;
		display: flex;
		flex-direction: column;
		width: 100%;
		height: 100%;
		min-height: 0;
		overflow: hidden;
		background: #090e17;
	}

	.desktop-toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex-wrap: wrap;
		flex-shrink: 0;
		gap: 12px;
		padding: 8px 14px;
		background: #151d2b;
		border-bottom: 1px solid #293344;
	}

	.desktop-metrics {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 24px;
	}

	.desktop-metric {
		display: flex;
		flex-direction: column;
		gap: 3px;
		min-width: 65px;
	}

	.metric-label {
		color: #94a3b8;
		font-size: 10px;
		font-weight: 500;
	}

	.metric-value {
		color: #e2e8f0;
		font-size: 12px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}

	.desktop-actions {
		display: flex;
		align-items: center;
		gap: 6px;
	}

	.desktop-action.ant-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 34px;
		height: 34px;
		padding: 0;
		font-size: 16px;
		color: #e2e8f0;
		background: #202b3c;
		border: 1px solid #354155;
		border-radius: 6px;
		box-shadow: none;
		transition: background 150ms ease,
		            border-color 150ms ease;
	}

	.desktop-action.ant-btn:hover {
		color: #ffffff;
		background: #30415a;
		border-color: #60a5fa;
	}

	.desktop-action.ant-btn:focus-visible {
		outline: 2px solid #60a5fa;
		outline-offset: 2px;
	}

	.desktop-action.ant-btn:disabled {
		opacity: 0.4;
		cursor: not-allowed;
	}

	.desktop-viewport {
		display: flex;
		flex: 1;
		align-items: center;
		justify-content: center;
		min-width: 0;
		min-height: 0;
		overflow: hidden;
		background: #05070b;
	}

	.desktop-canvas {
		display: block;
		width: 100%;
		height: 100%;
		min-width: 0;
		min-height: 0;
		object-fit: contain;
		background: #05070b;
	}

	.desktop-canvas:fullscreen {
		width: 100vw;
		height: 100vh;
		object-fit: contain;
		background: #000000;
	}

	.desktop-show-toolbar.ant-btn {
		position: absolute;
		top: 0;
		left: 50%;
		transform: translateX(-50%);
		z-index: 100;
		width: 48px;
		height: 26px;
		padding: 0;
		color: #ffffff;
		background: rgba(15, 23, 42, 0.85);
		border: none;
		border-radius: 0 0 8px 8px;
		box-shadow: none;
		opacity: 0;
		transition: opacity 150ms ease;
	}

	.desktop-show-toolbar.ant-btn:hover,
	.desktop-show-toolbar.ant-btn:focus-visible {
		opacity: 1;
		color: #ffffff;
		background: #1e293b;
	}

	@media (max-width: 640px) {

		.desktop-toolbar {
			padding: 8px;
			gap: 8px;
		}

		.desktop-metrics {
			gap: 12px;
		}

		.desktop-action.ant-btn {
			width: 30px;
			height: 30px;
		}
	}

	@media (hover: none) {
		.desktop-show-toolbar.ant-btn {
			opacity: 1;
		}
	}

	@media (prefers-reduced-motion: reduce) {

		.desktop-action.ant-btn,
		.desktop-show-toolbar.ant-btn {
			transition: none;
		}
	}
`;

function ScreenModal(props) {

	const [resolution, setResolution] = useState('0x0');
	const [bandwidth, setBandwidth] = useState(0);
	const [fps, setFps] = useState(0);

	const [toolbarVisible, setToolbarVisible] = useState(true);
	const [control, setControl] = useState(false);
	const [online, setOnline] = useState(false);

	const canvasRef = useCallback((e) => {

		if (e && props.open && !conn && !canvas) {

			secret = hex2ua(genRandHex(32));

			canvas = e;

			initCanvas(canvas);
			construct(canvas);
		}

	}, [props]);

	useEffect(() => {

		if (!props.open) {

			disconnect();
			canvas = null;
			setControl(false);
			setOnline(false);
			setResolution('0x0');
		}

		return disconnect;

	}, [props.open]);

	function disconnect() {
		clearInterval(ticker);
		if (ws) {
			ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
			ws.close();
			ws = null;
		}
		conn = false;
	}

	/* Initialize canvas */

	function initCanvas() {

		if (!canvas) return;

		ctx = canvas.getContext('2d', {
			alpha: false
		});
	}

	/* Existing WebSocket connection */

	function construct() {

		if (ctx !== null) {

			if (ws !== null && conn) {
				ws.close();
			}

			ws = new WebSocket(
				getBaseURL(
					true,
					`api/device/desktop?device=${props.device.id}&secret=${ua2hex(secret)}`
				)
			);

			ws.binaryType = 'arraybuffer';

			ws.onopen = () => {
				conn = true;
				setOnline(true);
			};

			ws.onmessage = (e) => {
				parseBlocks(e.data, canvas, ctx);
			};

			ws.onclose = () => {
				setOnline(false);
				setControl(false);

				if (conn) {

					conn = false;

					message.warn(
						i18n.t('COMMON.DISCONNECTED')
					);
				}
			};

			ws.onerror = (e) => {

				console.error(e);

				if (conn) {

					conn = false;

					message.warn(
						i18n.t('COMMON.DISCONNECTED')
					);

				} else {

					message.warn(
						i18n.t('COMMON.CONNECTION_FAILED')
					);
				}
			};

			clearInterval(ticker);

			ticker = setInterval(() => {

				setBandwidth(bytes);
				setFps(frames);

				bytes = 0;
				frames = 0;

				ticks++;

				if (ticks > 10 && conn) {

					ticks = 0;

					sendData({
						act: 'DESKTOP_PING'
					});
				}

			}, 1000);
		}
	}

	/* Fullscreen */

	function fullScreen() {

		canvas?.parentElement.requestFullscreen?.()
			.then(() => {
				navigator.keyboard?.lock?.();
				canvas.focus();
			})
			.catch(console.warn);
	}

	/* Refresh desktop */

	function refresh() {

		if (canvas && props.open) {

			if (!conn) {

				canvas.width = 1920;
				canvas.height = 1080;

				initCanvas(canvas);
				construct(canvas);

			} else {

				sendData({
					act: 'DESKTOP_SHOT'
				});
			}
		}
	}

	/* Download the displayed desktop image */

	function takeScreenshot() {

		if (!canvas || resolution === '0x0') {

			message.warning('No desktop image available');

			return;
		}

		try {

			canvas.toBlob((blob) => {

				if (!blob) {

					message.error('Screenshot failed');

					return;
				}

				const url = URL.createObjectURL(blob);

				const link = document.createElement('a');

				const timestamp = new Date()
					.toISOString()
					.replace(/[:.]/g, '-');

				link.href = url;

				link.download = `desktop-${timestamp}.png`;

				link.click();

				setTimeout(() => {
					URL.revokeObjectURL(url);
				}, 1000);

				message.success('Screenshot download started');

			}, 'image/png');

		} catch (error) {

			console.error(error);

			message.error('Unable to save screenshot');
		}
	}

	/* Existing frame parser */

	function parseBlocks(ab, canvas, canvasCtx) {

		ab = ab.slice(5);

		let dv = new DataView(ab);

		let op = dv.getUint8(0);

		if (op === 3) {

			handleJSON(ab.slice(1));

			return;
		}

		if (op === 2) {

			let width = dv.getUint16(3, false);
			let height = dv.getUint16(5, false);

			if (width === 0 || height === 0) return;

			canvas.width = width;
			canvas.height = height;

			setResolution(`${width}x${height}`);

			return;
		}

		if (op === 0) frames++;

		bytes += ab.byteLength;

		let offset = 1;

		while (offset < ab.byteLength) {

			let bl = dv.getUint16(offset + 0, false);
			let it = dv.getUint16(offset + 2, false);
			let dx = dv.getUint16(offset + 4, false);
			let dy = dv.getUint16(offset + 6, false);
			let bw = dv.getUint16(offset + 8, false);
			let bh = dv.getUint16(offset + 10, false);

			let il = bl - 10;

			offset += 12;

			updateImage(
				ab.slice(offset, offset + il),
				it,
				dx,
				dy,
				bw,
				bh,
				canvasCtx
			);

			offset += il;
		}

		dv = null;
	}

	/* Existing frame rendering */

	function updateImage(ab, it, dx, dy, bw, bh, canvasCtx) {

		if (it === 0) {

			canvasCtx.putImageData(

				new ImageData(
					new Uint8ClampedArray(ab),
					bw,
					bh
				),

				dx,
				dy,
				0,
				0,
				bw,
				bh
			);

		} else {

			const bitmap = createImageBitmap(

				new Blob([ab]),

				0,
				0,
				bw,
				bh

			);

			paint = paint.then(() => bitmap).then((ib) => {

				canvasCtx.drawImage(
					ib,
					0,
					0,
					bw,
					bh,
					dx,
					dy,
					bw,
					bh
				);
			}).catch(console.warn);
		}
	}

	/* Existing JSON handler */

	function handleJSON(ab) {

		let data = decrypt(ab, secret);

		try {

			data = JSON.parse(data);

		} catch (_) {}

		if (data?.act === 'WARN') {

			message.warn(
				data.msg
					? translate(data.msg)
					: i18n.t('COMMON.UNKNOWN_ERROR')
			);

			return;
		}

		if (data?.act === 'QUIT') {

			message.warn(
				data.msg
					? translate(data.msg)
					: i18n.t('COMMON.UNKNOWN_ERROR')
			);

			conn = false;

			ws.close();
		}
	}

	/* Existing packet transmission */

	function sendData(data) {

		if (conn) {

			let body = encrypt(
				str2ua(JSON.stringify(data)),
				secret
			);

			let buffer = new Uint8Array(
				body.length + 8
			);

			buffer.set(
				new Uint8Array([34, 22, 19, 17, 20, 3]),
				0
			);

			buffer.set(
				new Uint8Array([
					body.length >> 8,
					body.length & 0xFF
				]),
				6
			);

			buffer.set(body, 8);

			ws.send(buffer);
		}
	}

	/* Remote control */

	function sendInput(input) {
		sendData({act: 'DESKTOP_INPUT', data: input});
	}

	function sendCombo(codes) {
		codes.forEach(code => sendInput({type: 'key', code, down: true}));
		[...codes].reverse().forEach(code => sendInput({type: 'key', code, down: false}));
		canvas?.focus();
	}

	useEffect(() => {
		const el = canvas;
		if (!control || !el) return;
		const keys = new Set();
		const buttons = new Set();

		// object-fit: contain leaves bars around the picture, so map to the picture only
		const point = e => {
			const r = el.getBoundingClientRect();
			const scale = Math.min(r.width / el.width, r.height / el.height);
			const clamp = v => Math.min(1, Math.max(0, v));
			return {
				x: clamp((e.clientX - r.left - (r.width - el.width * scale) / 2) / (el.width * scale)),
				y: clamp((e.clientY - r.top - (r.height - el.height * scale) / 2) / (el.height * scale))
			};
		};
		const release = () => {
			keys.forEach(code => sendInput({type: 'key', code, down: false}));
			buttons.forEach(button => sendInput({type: 'up', button, x: -1, y: -1}));
			keys.clear();
			buttons.clear();
		};
		const handlers = {
			pointermove: e => {
				if (Date.now() - lastMove < 30) return;
				lastMove = Date.now();
				sendInput({type: 'move', ...point(e)});
			},
			pointerdown: e => {
				e.preventDefault();
				el.focus();
				el.setPointerCapture(e.pointerId);
				buttons.add(e.button);
				sendInput({type: 'down', button: e.button, ...point(e)});
			},
			pointerup: e => {
				buttons.delete(e.button);
				sendInput({type: 'up', button: e.button, ...point(e)});
			},
			wheel: e => {
				e.preventDefault();
				sendInput({type: 'wheel', delta: -Math.sign(e.deltaY) * 120, ...point(e)});
			},
			keydown: e => {
				e.preventDefault();
				e.stopPropagation();
				keys.add(e.code);
				sendInput({type: 'key', code: e.code, down: true});
			},
			keyup: e => {
				e.preventDefault();
				keys.delete(e.code);
				sendInput({type: 'key', code: e.code, down: false});
			},
			contextmenu: e => e.preventDefault(),
			blur: release
		};
		Object.entries(handlers).forEach(([n, f]) => el.addEventListener(n, f, {passive: false}));
		el.focus();
		return () => {
			release();
			Object.entries(handlers).forEach(([n, f]) => el.removeEventListener(n, f));
		};
	}, [control]);

	/* Desktop UI */

	return (

		<DraggableModal
			draggable={true}
			maskClosable={false}
			keyboard={false}
			destroyOnClose={true}
			modalTitle={title}
			footer={null}
			height={540}
			width={1000}
			bodyStyle={{
				padding: 0,
				overflow: 'hidden'
			}}
			{...props}
		>

			<style>{desktopStyles}</style>

			<div className="desktop-viewer">

				{/* Toolbar */}

				{toolbarVisible && (

					<div className="desktop-toolbar">

						<div className="desktop-metrics">

							<div className="desktop-metric">

								<span className="metric-label">
									{online ? 'Resolution' : 'Disconnected'}
								</span>

								<span className="metric-value">
									{
										resolution === '0x0'
											? '—'
											: resolution
									}
								</span>

							</div>

							<div className="desktop-metric">

								<span className="metric-label">
									Bandwidth
								</span>

								<span className="metric-value">
									{formatSize(bandwidth)}/s
								</span>

							</div>

							<div className="desktop-metric">

								<span className="metric-label">
									FPS
								</span>

								<span className="metric-value">
									{fps}
								</span>

							</div>

						</div>

						<div className="desktop-actions">

							<Button
								type={control ? 'primary' : 'default'}
								danger={control}
								onClick={() => setControl(!control)}
								disabled={!online || resolution === '0x0'}
							>
								{control ? 'Stop control' : 'Take control'}
							</Button>

							{control && [['Win', ['MetaLeft']], ['Alt+Tab', ['AltLeft', 'Tab']], ['Ctrl+Esc', ['ControlLeft', 'Escape']]].map(([label, codes]) =>
								<Button key={label} size="small" onClick={() => sendCombo(codes)}>{label}</Button>)}

							{/* Screenshot */}

							<Button
								className="desktop-action"
								icon={<CameraOutlined />}
								onClick={takeScreenshot}
								disabled={resolution === '0x0'}
								title="Screenshot"
								aria-label="Screenshot"
							/>

							{/* Refresh */}

							<Button
								className="desktop-action"
								icon={<ReloadOutlined />}
								onClick={refresh}
								title="Refresh"
								aria-label="Refresh"
							/>

							{/* Fullscreen */}

							<Button
								className="desktop-action"
								icon={<FullscreenOutlined />}
								onClick={fullScreen}
								title="Fullscreen"
								aria-label="Fullscreen"
							/>

							{/* Hide toolbar */}

							<Button
								className="desktop-action"
								icon={<UpOutlined />}
								onClick={() => setToolbarVisible(false)}
								title="Hide toolbar"
								aria-label="Hide toolbar"
							/>

						</div>

					</div>
				)}

				{/* Unhide toolbar */}

				{!toolbarVisible && (

					<Button
						className="desktop-show-toolbar"
						icon={<DownOutlined />}
						onClick={() => setToolbarVisible(true)}
						title="Show toolbar"
						aria-label="Show toolbar"
					/>

				)}

				{/* Desktop viewport */}

				<div className="desktop-viewport">

					<canvas
						id="painter"
						ref={canvasRef}
						className="desktop-canvas"
						tabIndex={0}
						style={{cursor: control ? 'crosshair' : 'default', touchAction: control ? 'none' : 'auto'}}
						aria-label="Remote desktop display"
					/>

				</div>

			</div>

		</DraggableModal>

	);
}

export default ScreenModal;