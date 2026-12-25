import React, {useEffect, useMemo, useRef, useState} from "react";
import {createPortal} from "react-dom";
import axios from "axios";
import ProTable from "@ant-design/pro-table";
import {
	Alert, Breadcrumb, Button, Dropdown, Image, Input, Menu, message, Modal,
	Popconfirm, Progress, Space, Spin, Switch, Tooltip, Typography
} from "antd";
import {
	ArrowLeftOutlined, ArrowRightOutlined, ArrowUpOutlined, CloseOutlined,
	EditOutlined, FileAddOutlined, FileImageOutlined, FileOutlined,
	FolderFilled, HddOutlined, HomeOutlined, LoadingOutlined, MoreOutlined,
	QuestionCircleOutlined, ReloadOutlined, UploadOutlined
} from "@ant-design/icons";
import Qs from "qs";
import dayjs from "dayjs";
import {VList} from "virtuallist-antd";
import AceEditor from "react-ace";
import AceBuilds from "ace-builds";
import "ace-builds/src-min-noconflict/ext-language_tools";
import "ace-builds/src-min-noconflict/ext-searchbox";
import "ace-builds/src-min-noconflict/ext-modelist";

// ---- adjust these 3 imports to your tree if needed ----
import i18n from "./locale/locale";                                  // or ./src/locale/locale
import {catchBlobReq, formatSize, orderCompare, post, preventClose, request, waitTime} from "./src/utils/utils"; // or ./utils/utils
import DraggableModal from "./src/modal";                            // or ./modal
// -------------------------------------------------------

// ============================ inlined explorer.css ============================

const EXPLORER_CSS = `
a { user-select: none; }
.fm .ant-table-body { max-height: 360px; min-height: 360px; }
.ant-breadcrumb { overflow-x: hidden; white-space: nowrap; }
.ant-pro-table-list-toolbar { overflow: hidden; -ms-overflow-style: none; scrollbar-width: none; }
.ant-pro-table-list-toolbar::-webkit-scrollbar { display: none; }
.editor-modal, .editor-modal > .ant-modal-content {
    top: 0; margin: 0; padding: 0; height: 100%; width: 100% !important; max-width: 100% !important;
}
.editor-modal > .ant-modal-content > .ant-modal-body { height: calc(100% - 110px); }
.file-row { user-select: none; cursor: pointer; }
.fm { outline: none; }
.fm-drag { outline: 2px dashed #1890ff; outline-offset: -4px; }
.fm-nav { display: flex; align-items: center; gap: 2px; padding: 8px 8px 0; }
.fm-address { flex: 1; min-width: 0; }
.fm-menu { position: fixed; z-index: 1100; width: 180px; padding: 4px; background: #fff; border-radius: 8px; box-shadow: 0 6px 24px #0004; }
.fm-menu button { display: block; width: 100%; height: 32px; padding: 0 12px; border: 0; border-radius: 4px; background: none; color: #222; text-align: left; cursor: pointer; }
.fm-menu button:hover, .fm-menu button:focus-visible { background: #0000000f; }
.fm-menu button.danger { color: #cf1322; }
`;

if (typeof document !== "undefined") {
	const STYLE_ID = "oes-explorer-css";
	if (!document.getElementById(STYLE_ID)) {
		const style = document.createElement("style");
		style.id = STYLE_ID;
		style.textContent = EXPLORER_CSS;
		document.head.appendChild(style);
	}
}

// ============================ shared module state ============================

const ModeList = AceBuilds.require("ace/ext/modelist");

// ============================ TextEditor (was editor.js) ====================

// 0: not modified, 1: modified but not saved, 2: modified and saved.
let fileStatus = 0;
let editorConfig = getEditorConfig();
try {
	require("ace-builds/src-min-noconflict/theme-" + editorConfig.theme);
} catch (e) {
	require("ace-builds/src-min-noconflict/theme-idle_fingers");
	editorConfig.theme = "idle_fingers";
}

function getEditorConfig() {
	let config = localStorage.getItem("editorConfig");
	if (config) {
		try {
			config = JSON.parse(config);
		} catch (e) {
			config = null;
		}
	}
	if (!config) {
		config = {fontSize: 15, theme: "idle_fingers"};
	}
	return config;
}

function setEditorConfig(config) {
	localStorage.setItem("editorConfig", JSON.stringify(config));
}

function TextEditor(props) {
	const [cancelConfirm, setCancelConfirm] = useState(false);
	const [fileContent, setFileContent] = useState("");
	const [editorTheme, setEditorTheme] = useState(editorConfig.theme);
	const [editorMode, setEditorMode] = useState("text");
	const [loading, setLoading] = useState(false);
	const [open, setOpen] = useState(props.file);
	const editorRef = useRef();

	const fontMenu = (
		<Menu onClick={onFontMenuClick}>
			<Menu.Item key="enlarge">{i18n.t("EXPLORER.ENLARGE")}</Menu.Item>
			<Menu.Item key="shrink">{i18n.t("EXPLORER.SHRINK")}</Menu.Item>
		</Menu>
	);
	const editorThemes = {
		"github": "GitHub",
		"monokai": "Monokai",
		"tomorrow": "Tomorrow",
		"twilight": "Twilight",
		"eclipse": "Eclipse",
		"kuroir": "Kuroir",
		"xcode": "XCode",
		"idle_fingers": "Idle Fingers",
	};
	const themeMenu = (
		<Menu onClick={onThemeMenuClick}>
			{Object.keys(editorThemes).map(key =>
				<Menu.Item disabled={editorTheme === key} key={key}>
					{editorThemes[key]}
				</Menu.Item>
			)}
		</Menu>
	);

	useEffect(() => {
		if (props.file) {
			let fileMode = ModeList.getModeForPath(props.file);
			if (!fileMode) {
				fileMode = {name: "text"};
			}
			try {
				require("ace-builds/src-min-noconflict/mode-" + fileMode.name);
			} catch (e) {
				require("ace-builds/src-min-noconflict/mode-text");
			}
			setOpen(true);
			setFileContent(props.content);
			setEditorMode(fileMode);
		}
		fileStatus = 0;
		setCancelConfirm(false);
		window.onbeforeunload = null;
	}, [props.file]);

	function onFontMenuClick(e) {
		let currentFontSize = parseInt(editorRef.current.editor.getFontSize());
		currentFontSize = isNaN(currentFontSize) ? 15 : currentFontSize;
		if (e.key === "enlarge") {
			currentFontSize++;
			editorRef.current.editor.setFontSize(currentFontSize);
		} else if (e.key === "shrink") {
			if (currentFontSize <= 14) {
				message.warn(i18n.t("EXPLORER.REACHED_MIN_FONT_SIZE"));
				return;
			}
			currentFontSize--;
			editorRef.current.editor.setFontSize(currentFontSize);
		}
		editorConfig.fontSize = currentFontSize;
		setEditorConfig(editorConfig);
	}

	function onThemeMenuClick(e) {
		require("ace-builds/src-min-noconflict/theme-" + e.key);
		setEditorTheme(e.key);
		editorConfig.theme = e.key;
		setEditorConfig(editorConfig);
		editorRef.current.editor.setTheme("ace/theme/" + e.key);
	}

	function onForceCancel(reload) {
		setCancelConfirm(false);
		setTimeout(() => {
			setOpen(false);
			setFileContent("");
			window.onbeforeunload = null;
			props.onCancel(reload);
		}, 150);
	}

	function onExitCancel() {
		setCancelConfirm(false);
	}

	function onCancel() {
		if (loading) return;
		if (fileStatus === 1) {
			setCancelConfirm(true);
		} else {
			setOpen(false);
			setFileContent("");
			window.onbeforeunload = null;
			props.onCancel(fileStatus === 2);
		}
	}

	async function onConfirm(onSave) {
		if (loading) return;
		setLoading(true);
		await waitTime(300);
		const params = Qs.stringify({
			device: props.device.id,
			path: props.path,
			file: props.file,
		});
		axios.post(
			"/api/device/file/upload?" + params,
			editorRef.current.editor.getValue(),
			{
				headers: {"Content-Type": "application/octet-stream"},
				timeout: 10000,
			}
		).then(res => {
			let data = res.data;
			if (data.code === 0) {
				fileStatus = 2;
				window.onbeforeunload = null;
				message.success(i18n.t("EXPLORER.FILE_SAVE_SUCCESSFULLY"));
				if (typeof onSave === "function") onSave();
			}
		}).catch(err => {
			message.error(i18n.t("EXPLORER.FILE_SAVE_FAILED") + i18n.t("COMMON.COLON") + err.message);
		}).finally(() => {
			setLoading(false);
		});
	}

	return (
		<Modal
			title={props.file}
			mask={false}
			keyboard={false}
			open={open}
			maskClosable={false}
			className="editor-modal"
			closeIcon={loading ? <Spin indicator={<LoadingOutlined/>}/> : <CloseOutlined/>}
			onCancel={onCancel}
			footer={null}
			destroyOnClose
		>
			<Alert
				closable={false}
				message={
					<Space size={16}>
						<a onClick={onConfirm}>{i18n.t("EXPLORER.SAVE")}</a>
						<a onClick={() => editorRef.current.editor.execCommand("find")}>{i18n.t("EXPLORER.SEARCH")}</a>
						<a onClick={() => editorRef.current.editor.execCommand("replace")}>{i18n.t("EXPLORER.REPLACE")}</a>
						<Dropdown overlay={fontMenu}>
							<a>{i18n.t("EXPLORER.FONT")}</a>
						</Dropdown>
						<Dropdown overlay={themeMenu}>
							<a>{i18n.t("EXPLORER.THEME")}</a>
						</Dropdown>
					</Space>
				}
				style={{marginBottom: "12px"}}
			/>
			<AceEditor
				ref={editorRef}
				mode={editorMode.name}
				theme={editorTheme}
				name="text-editor"
				width="100%"
				height="100%"
				commands={[
					{name: "save", bindKey: {win: "Ctrl-S", mac: "Command-S"}, exec: onConfirm},
					{name: "find", bindKey: {win: "Ctrl-F", mac: "Command-F"}, exec: "find"},
					{name: "replace", bindKey: {win: "Ctrl-H", mac: "Command-H"}, exec: "replace"},
				]}
				value={fileContent}
				onChange={val => {
					if (!open) return;
					if (val.length === fileContent.length) {
						if (val === fileContent) return;
					}
					window.onbeforeunload = preventClose;
					setFileContent(val);
					fileStatus = 1;
				}}
				debounceChangePeriod={100}
				fontSize={editorConfig.fontSize}
				editorProps={{$blockScrolling: true}}
				setOptions={{enableBasicAutocompletion: true}}
			/>
			<Modal
				closable={true}
				open={cancelConfirm}
				onCancel={onExitCancel}
				footer={[
					<Button key="cancel" onClick={onExitCancel}>{i18n.t("EXPLORER.CANCEL")}</Button>,
					<Button type="danger" key="doNotSave" onClick={onForceCancel.bind(null, false)}>
						{i18n.t("EXPLORER.FILE_DO_NOT_SAVE")}
					</Button>,
					<Button type="primary" key="save" onClick={onConfirm.bind(null, onForceCancel.bind(null, true))}>
						{i18n.t("EXPLORER.SAVE")}
					</Button>,
				]}
			>
				{i18n.t("EXPLORER.NOT_SAVED_CONFIRM")}
			</Modal>
		</Modal>
	);
}

// ============================ FileUploader (was uploader.js) =================

let abortController = null;

function FileUploader(props) {
	const [open, setOpen] = useState(!!props.file);
	const [percent, setPercent] = useState(0);
	const [status, setStatus] = useState(0);
	// 0: ready, 1: uploading, 2: success, 3: fail, 4: cancel

	useEffect(() => {
		setStatus(0);
		if (props.file) {
			setOpen(true);
			setPercent(0);
		}
	}, [props.file]);

	function onConfirm() {
		if (status !== 0) {
			onCancel();
			return;
		}
		const params = Qs.stringify({
			device: props.device.id,
			path: props.path,
			file: props.file.name,
		});
		let uploadStatus = 1;
		setStatus(1);
		window.onbeforeunload = preventClose;
		abortController = new AbortController();
		axios.post(
			"/api/device/file/upload?" + params,
			props.file,
			{
				headers: {"Content-Type": "application/octet-stream"},
				timeout: 0,
				onUploadProgress: (progressEvent) => {
					let percentCompleted = Math.round((progressEvent.loaded * 100) / (progressEvent.total || props.file.size || 1));
					setPercent(percentCompleted);
				},
				signal: abortController.signal,
			}
		).then(res => {
			let data = res.data;
			if (data.code === 0) {
				uploadStatus = 2;
				setStatus(2);
				message.success(i18n.t("EXPLORER.UPLOAD_SUCCESS"));
			} else {
				uploadStatus = 3;
				setStatus(3);
				message.error(data.msg || i18n.t("EXPLORER.UPLOAD_FAILED"));
			}
		}).catch(err => {
			if (axios.isCancel(err)) {
				uploadStatus = 4;
				setStatus(4);
				message.error(i18n.t("EXPLORER.UPLOAD_ABORTED"));
			} else {
				uploadStatus = 3;
				setStatus(3);
				message.error(i18n.t("EXPLORER.UPLOAD_FAILED") + i18n.t("COMMON.COLON") + err.message);
			}
		}).finally(() => {
			abortController = null;
			window.onbeforeunload = null;
			setTimeout(() => {
				setOpen(false);
				if (uploadStatus === 2) {
					props.onSuccess();
				} else {
					props.onCancel();
				}
			}, 1500);
		});
	}

	function onCancel() {
		if (status === 0) {
			setOpen(false);
			setTimeout(props.onCancel, 300);
			return;
		}
		if (status === 1) {
			Modal.confirm({
				autoFocusButton: "cancel",
				content: i18n.t("EXPLORER.UPLOAD_CANCEL_CONFIRM"),
				onOk: () => {
					abortController?.abort();
				},
				okButtonProps: {danger: true},
			});
			return;
		}
		setTimeout(() => {
			setOpen(false);
			setTimeout(props.onCancel, 300);
		}, 1500);
	}

	function getDescription() {
		switch (status) {
			case 1: return percent + "%";
			case 2: return i18n.t("EXPLORER.UPLOAD_SUCCESS");
			case 3: return i18n.t("EXPLORER.UPLOAD_FAILED");
			case 4: return i18n.t("EXPLORER.UPLOAD_ABORTED");
			default: return i18n.t("EXPLORER.UPLOAD");
		}
	}

	return (
		<DraggableModal
			centered
			draggable
			open={open}
			closable={false}
			keyboard={false}
			maskClosable={false}
			destroyOnClose={true}
			confirmLoading={status === 1}
			okText={i18n.t(status === 1 ? "EXPLORER.UPLOADING" : "EXPLORER.UPLOAD")}
			modalTitle={i18n.t(status === 1 ? "EXPLORER.UPLOADING" : "EXPLORER.UPLOAD")}
			okButtonProps={{disabled: status !== 0}}
			cancelButtonProps={{disabled: status > 1}}
			onCancel={onCancel}
			onOk={onConfirm}
			width={550}
		>
			<div>
				<span style={{whiteSpace: "nowrap", fontSize: "20px", marginRight: "10px"}}>
					{getDescription()}
				</span>
				<Typography.Text ellipsis={{rows: 1}} style={{maxWidth: "calc(100% - 140px)"}}>
					{props.file.name}
				</Typography.Text>
				<span style={{whiteSpace: "nowrap"}}>{"（" + formatSize(props.file.size) + "）"}</span>
			</div>
			<Progress strokeLinecap="butt" percent={percent} showInfo={false}/>
		</DraggableModal>
	);
}

// ============================ FileBrowser (was explorer.jsx) =================

let isWindows = false;
let position = "";
let fileList = [];
let rows = [];
let shown = "/";
let latest = 0;
const IMAGES = ["jpg", "jpeg", "png", "gif", "bmp", "webp"];
// Set to true once the device client handles FILES_MKDIR and FILE_RENAME.
const CLIENT_HAS_MKDIR_RENAME = false;
const t = (key, text) => i18n.t("EXPLORER." + key, text);

function FileBrowser(props) {
	const [path, setPath] = useState(`/`);
	const [preview, setPreview] = useState("");
	const [loading, setLoading] = useState(false);
	const [draggable, setDraggable] = useState(true);
	const [queue, setQueue] = useState([]);
	const [menu, setMenu] = useState(null);
	const [error, setError] = useState("");
	const [address, setAddress] = useState(null);
	const [hidden, setHidden] = useState(true);
	const [dragging, setDragging] = useState(false);
	const hist = useRef({back: [], next: []});
	const input = useRef();
	const [editingFile, setEditingFile] = useState("");
	const [editingContent, setEditingContent] = useState("");
	const [selectedRowKeys, setSelectedRowKeys] = useState([]);

	const columns = [
		{
			key: "Name",
			title: i18n.t("EXPLORER.FILE_NAME"),
			dataIndex: "name",
			ellipsis: true,
			width: 200,
			sorter: (a, b) => orderCompare(a.name, b.name),
			render: (_, file) => <Space>{icon(file)}{file.name}</Space>,
		},
		{
			key: "Size",
			title: i18n.t("EXPLORER.FILE_SIZE"),
			dataIndex: "size",
			ellipsis: true,
			width: 70,
			sorter: (a, b) => a.size - b.size,
			renderText: (size, file) => file.type === 0 || file.type === 2 ? formatSize(size) : "-",
		},
		{
			key: "Time",
			title: i18n.t("EXPLORER.DATE_MODIFIED"),
			dataIndex: "time",
			ellipsis: true,
			width: 110,
			sorter: (a, b) => a.time - b.time,
			renderText: (ts, file) => file.type === 0 ? dayjs.unix(ts).format(i18n.t("EXPLORER.DATE_TIME_FORMAT")) : "-",
		},
		{
			key: "Option",
			width: 40,
			title: "",
			render: (_, file) => <Button type="text" size="small" aria-label="Actions" icon={<MoreOutlined/>} onClick={e => openMenu(e, file)}/>,
		},
	];
	const options = {show: true, search: true, reload: false, density: false, setting: false};
	const tableRef = useRef();
	const virtualTable = useMemo(() => VList({height: 360, vid: "file-table"}), []);

	const alertOptionRenderer = () => (
		<Space size={16}>
			<Popconfirm title={i18n.t("EXPLORER.DOWNLOAD_MULTI_CONFIRM")} onConfirm={() => downloadFiles(selectedRowKeys)}>
				<a>{i18n.t("EXPLORER.DOWNLOAD")}</a>
			</Popconfirm>
			<Popconfirm title={i18n.t("EXPLORER.DELETE_MULTI_CONFIRM")} onConfirm={() => removeFiles(selectedRowKeys)}>
				<a>{i18n.t("EXPLORER.DELETE")}</a>
			</Popconfirm>
		</Space>
	);

	useEffect(() => {
		if (props.device) {
			isWindows = props.device.os === "windows";
			position = shown = "/";
			setPath(`/`);
		}
		if (props.open) {
			fileList = rows = [];
			hist.current = {back: [], next: []};
			setError("");
			setLoading(false);
		}
	}, [props.device, props.open]);

	useEffect(() => {
		if (!menu) return;
		const close = () => setMenu(null);
		const events = ["click", "resize", "blur", "wheel"];
		events.forEach(e => window.addEventListener(e, close));
		return () => events.forEach(e => window.removeEventListener(e, close));
	}, [menu]);

	const atRoot = () => path === "/" || path === "\\" || path.length === 0;

	function icon(file) {
		if (file.type === 2) return <HddOutlined/>;
		if (file.type === 1) return <FolderFilled style={{color: "#e8b339"}}/>;
		return IMAGES.includes(file.name.split(".").pop().toLowerCase()) ? <FileImageOutlined/> : <FileOutlined/>;
	}

	function openMenu(e, file) {
		e.preventDefault();
		e.stopPropagation();
		setMenu({x: e.clientX, y: e.clientY, file});
	}

	function menuItems(file) {
		const common = [
			[t("UPLOAD", "Upload"), uploadFile],
			[t("NEW_FILE", "New file"), newFile],
			CLIENT_HAS_MKDIR_RENAME && [t("NEW_FOLDER", "New folder"), newFolder],
			[t("REFRESH", "Refresh"), () => tableRef.current.reload()],
		];
		if (!file) return common.filter(Boolean);
		const many = selectedRowKeys.length > 1 && selectedRowKeys.includes(file.name);
		const target = many ? selectedRowKeys : file.name;
		return [
			!many && [t("OPEN", "Open"), () => onRowClick(file)],
			!many && file.type === 0 && [t("EDIT_AS_TEXT", "Edit as text"), () => textEdit(file)],
			file.type !== 2 && [t("DOWNLOAD", "Download"), () => downloadFiles(target)],
			!many && [t("COPY_PATH", "Copy path"), () => copyPath(file)],
			CLIENT_HAS_MKDIR_RENAME && !many && file.type !== 2 && [t("RENAME", "Rename"), () => renameFile(file)],
			file.type !== 2 && [t("DELETE", "Delete"), () => confirmRemove(target), true],
			...common,
		].filter(Boolean);
	}

	function copyPath(file) {
		const full = (isWindows && atRoot() ? "" : path) + file.name;
		if (!navigator.clipboard) return window.prompt(t("COPY_PATH", "Copy path"), full);
		navigator.clipboard.writeText(full).then(() => message.success(t("COPIED", "Path copied")));
	}

	function confirmRemove(target) {
		Modal.confirm({
			icon: <QuestionCircleOutlined/>,
			content: Array.isArray(target)
				? `${t("DELETE_MULTI_CONFIRM")} (${target.length})`
				: `${t("DELETE", "Delete")} "${target}"?`,
			okButtonProps: {danger: true},
			onOk: () => removeFiles(target),
		});
	}

	function newFile() {
		if (isWindows && atRoot()) return message.error(t("UPLOAD_INVALID_PATH"));
		const name = window.prompt(t("NEW_FILE", "New file"), "new.txt")?.trim();
		if (!name) return;
		if (/[\\/]/.test(name) || fileList.some(f => f.name === name)) {
			return message.error(t("NAME_INVALID", "Name is invalid or already exists"));
		}
		const params = Qs.stringify({device: props.device.id, path, file: name});
		axios.post("/api/device/file/upload?" + params, "", {
			headers: {"Content-Type": "application/octet-stream"}, timeout: 10000,
		}).then(res => {
			if (res.data.code === 0) tableRef.current.reload();
		}).catch(err => message.error(err.message));
	}

	function askName(title, initial) {
		if (isWindows && atRoot()) {
			message.error(t("UPLOAD_INVALID_PATH"));
			return;
		}
		const name = window.prompt(title, initial)?.trim();
		if (!name || name === initial) return;
		if (name === "." || name === ".." || /[\\/]/.test(name) || fileList.some(f => f.name === name)) {
			message.error(t("NAME_INVALID", "Name is invalid or already exists"));
			return;
		}
		return name;
	}

	function fileAction(action, data) {
		request(`/api/device/file/${action}`, {...data, device: props.device.id}).then(res => {
			if (res.data.code === 0) tableRef.current.reload();
		}).catch(err => message.error(err.response?.data?.msg || err.message));
	}

	function newFolder() {
		const name = askName(t("NEW_FOLDER", "New folder"), "");
		if (name) fileAction("mkdir", {path: path + name});
	}

	function renameFile(file) {
		const name = askName(t("RENAME", "Rename"), file.name);
		if (name) fileAction("rename", {from: path + file.name, to: path + name});
	}

	function onKeyDown(e) {
		if (e.target.tagName === "INPUT" && e.target.type !== "checkbox") return;
		if (e.key === "F5") tableRef.current.reload();
		else if (e.key === "Backspace") goUp();
		else if (e.key === "Delete" && selectedRowKeys.length) confirmRemove(selectedRowKeys);
		else if (e.key === "Escape" && menu) setMenu(null);
		else return;
		e.preventDefault();
		e.stopPropagation();
	}

	function onRowClick(file) {
		const separator = isWindows ? "\\" : "/";
		if (file.type !== 0) {
			if (isWindows) {
				if (path === "/" || path === "\\" || path.length === 0) {
					listFiles(file.name + separator);
					return;
				}
			}
			listFiles(path + file.name + separator);
			return;
		}
		const ext = file.name.split(".").pop().toLowerCase();
		if (IMAGES.includes(ext) && file.size <= 2 << 22) {
			imgPreview(file);
			return;
		}
		if (file.size <= 2 << 20) {
			const result = ModeList.getModeForPath(file.name);
			if (result && result.extRe.test(file.name)) {
				textEdit(file);
				return;
			}
		}
		downloadFiles(file.name);
	}

	function imgPreview(file) {
		setLoading(true);
		request("/api/device/file/get", {device: props.device.id, files: path + file.name}, {}, {
			responseType: "blob",
			timeout: 10000,
		}).then(res => {
			if (res.status === 200) {
				if (preview.length > 0) URL.revokeObjectURL(preview);
				setPreview(URL.createObjectURL(res.data));
			}
		}).catch(catchBlobReq).finally(() => setLoading(false));
	}

	function textEdit(file) {
		if (file.size > 2 << 20) {
			message.warn(i18n.t("EXPLORER.FILE_TOO_LARGE"));
			return;
		}
		if (editingFile) return;
		setLoading(true);
		request("/api/device/file/text", {device: props.device.id, file: path + file.name}, {}, {
			responseType: "blob",
			timeout: 7000,
		}).then(res => {
			if (res.status === 200) {
				res.data.text().then(str => {
					setEditingContent(str);
					setDraggable(false);
					setEditingFile(file.name);
				});
			}
		}).catch(catchBlobReq).finally(() => setLoading(false));
	}

	function listFiles(newPath, record = true) {
		if (loading) return;
		if (record && newPath !== position) {
			hist.current.back.push(position);
			hist.current.next = [];
		}
		position = newPath;
		setSelectedRowKeys([]);
		tableRef.current.reload();
	}

	function travel(from, to) {
		if (loading || !hist.current[from].length) return;
		hist.current[to].push(position);
		listFiles(hist.current[from].pop(), false);
	}

	function goUp() {
		if (!atRoot()) listFiles(getParentPath(path));
	}

	function goAddress(value) {
		const sep = isWindows ? "\\" : "/";
		setAddress(null);
		if (value.trim()) listFiles(value.endsWith(sep) ? value : value + sep);
	}

	function getParentPath(p) {
		let separator = isWindows ? "\\" : "/";
		let tempPath = p.substring(0, p.length - 1);
		let pathArr = tempPath.split(separator);
		pathArr.pop();
		if (pathArr.length === 0) return `/`;
		return pathArr.join(separator) + separator;
	}

	function uploadFile() {
		if (isWindows && atRoot()) {
			message.error(t("UPLOAD_INVALID_PATH"));
			return;
		}
		input.current.click();
	}

	function addUploads(files) {
		if (!files.length) return;
		if (isWindows && atRoot()) return message.error(t("UPLOAD_INVALID_PATH"));
		const start = () => {
			setQueue(q => [...q, ...files]);
			setDraggable(false);
		};
		const exists = files.filter(f => fileList.some(x => x.type === 0 && x.name === f.name));
		if (!exists.length) return start();
		Modal.confirm({
			autoFocusButton: "cancel",
			content: t("OVERWRITE_CONFIRM").replace("{0}", exists.map(f => f.name).join(", ")),
			okText: t("OVERWRITE"),
			okButtonProps: {danger: true},
			onOk: start,
		});
	}

	function onDrop(e) {
		e.preventDefault();
		setDragging(false);
		addUploads(Array.from(e.dataTransfer.items)
			.filter(i => i.kind === "file" && !i.webkitGetAsEntry?.()?.isDirectory)
			.map(i => i.getAsFile()));
	}

	function onUploadDone(success) {
		if (success) tableRef.current.reload();
		setQueue(q => q.slice(1));
		if (queue.length <= 1) setDraggable(true);
	}

	function downloadFiles(items) {
		if (path === "/" || path === "\\" || path.length === 0) {
			if (isWindows) {
				message.error(i18n.t("EXPLORER.DOWNLOAD_VOLUMES_ERROR"));
				return;
			}
		}
		let files = [];
		if (Array.isArray(items)) {
			for (let i = 0; i < items.length; i++) {
				if (items[i] === "..") continue;
				files.push(path + items[i]);
			}
		} else {
			files = path + items;
		}
		post(location.origin + location.pathname + "api/device/file/get", {
			files: files,
			device: props.device.id,
		});
	}

	function removeFiles(items) {
		if (path === "/" || path === "\\" || path.length === 0) {
			if (isWindows) {
				message.error(i18n.t("EXPLORER.DELETE_INVALID_PATH"));
				return;
			}
		}
		let files = [];
		if (Array.isArray(items)) {
			for (let i = 0; i < items.length; i++) {
				if (items[i] === "..") continue;
				files.push(path + items[i]);
			}
		} else {
			files = path + items;
		}
		request(`/api/device/file/remove`, {
			files: files,
			device: props.device.id,
		}, {}, {
			transformRequest: [v => Qs.stringify(v, {indices: false})],
		}).then(res => {
			let data = res.data;
			if (data.code === 0) {
				message.success(i18n.t("EXPLORER.DELETE_SUCCESS"));
				tableRef.current.reload();
			}
		});
	}

	async function getData(form) {
		const id = ++latest, target = position;
		await waitTime(300);
		let data, reason = "";
		for (let attempt = 0; attempt < 3 && id === latest; attempt++) {
			try {
				data = (await request("/api/device/file/list", {path: target, device: props.device.id})).data;
				break;
			} catch (e) {
				reason = e.message;
				if (e.response && e.response.status < 500) break;
				await waitTime(1000 * 2 ** attempt);
			}
		}
		if (id !== latest) return {data: rows, success: true};
		setLoading(false);
		if (data?.code !== 0) {
			position = shown;
			setError(`${target}: ${data?.msg || reason || i18n.t("COMMON.UNKNOWN_ERROR")}`);
			return {data: rows, success: true};
		}
		setError("");
		if (shown !== target) setSelectedRowKeys([]);
		shown = target;
		setPath(target);
		fileList = data.data.files;
		const keyword = (form.keyword ?? "").toLowerCase();
		const exp = keyword.replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*").replace(/\?/g, ".");
		const regexp = new RegExp(`^${exp}$`, "i");
		rows = fileList
			.filter(f => hidden || !f.name.startsWith("."))
			.filter(f => !keyword || f.name.toLowerCase().includes(keyword) || regexp.test(f.name))
			.sort((a, b) => (b.type - a.type) || orderCompare(a.name, b.name));
		return {data: rows, success: true, total: rows.length};
	}

	useEffect(() => {
		tableRef.current?.reload();
	}, [hidden]);

	const tool = (key, title, glyph, onClick, disabled) =>
		<Tooltip key={key} title={title}>
			<Button type="text" aria-label={title} icon={glyph} onClick={onClick} disabled={disabled}/>
		</Tooltip>;

	return (
		<DraggableModal
			draggable={draggable}
			maskClosable={false}
			destroyOnClose={true}
			modalTitle={i18n.t("EXPLORER.TITLE")}
			footer={null}
			width={960}
			bodyStyle={{padding: 0}}
			{...props}
		>
			<div
				className={dragging ? "fm fm-drag" : "fm"}
				tabIndex={0}
				onKeyDown={onKeyDown}
				onContextMenu={e => e.target.tagName !== "INPUT" && openMenu(e)}
				onDragOver={e => {
					if (!e.dataTransfer.types.includes("Files")) return;
					e.preventDefault();
					setDragging(true);
				}}
				onDragLeave={e => !e.currentTarget.contains(e.relatedTarget) && setDragging(false)}
				onDrop={onDrop}
			>
				<div className="fm-nav">
					{tool("back", t("BACK", "Back"), <ArrowLeftOutlined/>, () => travel("back", "next"), !hist.current.back.length)}
					{tool("next", t("FORWARD", "Forward"), <ArrowRightOutlined/>, () => travel("next", "back"), !hist.current.next.length)}
					{tool("parent", t("UP", "Up one folder"), <ArrowUpOutlined/>, goUp, atRoot())}
					<div className="fm-address">
						{address === null
							? <Navigator path={path} loading={loading} onClick={p => listFiles(p)}/>
							: <Input autoFocus value={address} onChange={e => setAddress(e.target.value)}
								onPressEnter={() => goAddress(address)} onBlur={() => setAddress(null)}/>}
					</div>
					{tool("edit", t("EDIT_PATH", "Type a path"), <EditOutlined/>, () => setAddress(path))}
				</div>
				{error && <Alert type="error" showIcon message={error} action={<Button size="small" onClick={() => tableRef.current.reload()}>{t("RETRY", "Retry")}</Button>}/>}
				<ProTable
					rowKey="name"
					tableStyle={{minHeight: 360}}
					onRow={file => ({
						onDoubleClick: onRowClick.bind(null, file),
						onContextMenu: e => openMenu(e, file),
					})}
					scroll={{scrollToFirstRowOnChange: true, y: 360}}
					search={false}
					size="small"
					loading={loading}
					rowClassName="file-row"
					onLoadingChange={setLoading}
					rowSelection={{
						selectedRowKeys,
						onChange: setSelectedRowKeys,
						alwaysShowAlert: true,
					}}
					tableAlertRender={() =>
						i18n.t("EXPLORER.MULTI_SELECT_LABEL")
							.replace("{0}", String(selectedRowKeys.length))
							.replace("{1}", String(fileList.length))
					}
					tableAlertOptionRender={selectedRowKeys.length === 0 ? null : alertOptionRenderer}
					options={options}
					toolBarRender={() => [
						<Switch key="hidden" checked={hidden} onChange={setHidden}
							checkedChildren={t("HIDDEN_ON", "Hidden files")}
							unCheckedChildren={t("HIDDEN_OFF", "No hidden")}/>,
						tool("new", t("NEW_FILE", "New file"), <FileAddOutlined/>, newFile),
						tool("up", t("UPLOAD", "Upload"), <UploadOutlined/>, uploadFile),
						tool("reload", t("REFRESH", "Refresh"), <ReloadOutlined/>, () => tableRef.current.reload()),
					]}
					columns={columns}
					request={getData}
					pagination={false}
					actionRef={tableRef}
					components={virtualTable}
				/>
			</div>
			{menu && createPortal(
				<div className="fm-menu" role="menu" style={{
					left: Math.min(menu.x, window.innerWidth - 190),
					top: Math.max(0, Math.min(menu.y, window.innerHeight - menuItems(menu.file).length * 32 - 10)),
				}} onContextMenu={e => e.preventDefault()}>
					{menuItems(menu.file).map(([label, run, danger]) =>
						<button type="button" role="menuitem" key={label} className={danger ? "danger" : ""}
							onClick={() => {setMenu(null); run();}}>{label}</button>)}
				</div>, document.body)}
			<input ref={input} type="file" multiple style={{display: "none"}} onChange={e => {
				addUploads(Array.from(e.target.files));
				e.target.value = null;
			}}/>
			{editingFile &&
				<TextEditor
					path={path}
					file={editingFile}
					device={props.device}
					content={editingContent}
					onCancel={reload => {
						setEditingFile("");
						setEditingContent("");
						setDraggable(true);
						if (reload) tableRef.current.reload();
					}}
				/>}
			<FileUploader
				path={path}
				file={queue[0] || false}
				device={props.device}
				onSuccess={() => onUploadDone(true)}
				onCancel={() => onUploadDone(false)}
			/>
			<Image
				preview={{
					visible: !!preview,
					src: preview,
					onVisibleChange: () => {
						URL.revokeObjectURL(preview);
						setPreview("");
					},
				}}
			/>
		</DraggableModal>
	);
}

// ============================ Navigator =====================================

function Navigator(props) {
	let separator = isWindows ? "\\" : "/";
	let path = [];
	let pathItems = [];
	let tempPath = props.path;
	if (tempPath.endsWith(separator)) {
		tempPath = tempPath.substring(0, tempPath.length - 1);
	}
	if (tempPath.length > 0 && tempPath !== "/" && tempPath !== "\\") {
		path = tempPath.split(separator);
	}
	for (let i = 0; i < path.length; i++) {
		let name = path[i];
		if (i === 0 && isWindows) {
			if (name.endsWith(":")) name = name.substring(0, name.length - 1);
		}
		pathItems.push({
			name: name,
			path: path.slice(0, i + 1).join(separator) + separator,
		});
	}
	if (path.length > 0 && isWindows) {
		let first = path[0];
		if (first.endsWith(":")) first = first.substring(0, first.length - 1);
		path[0] = first;
	}
	pathItems.pop();

	return (
		<Breadcrumb style={{marginLeft: "10px", marginRight: "10px"}} disabled={props.loading}>
			<Breadcrumb.Item style={{cursor: "pointer"}} onClick={props.onClick.bind(null, "/")}>
				<HomeOutlined/>
			</Breadcrumb.Item>
			{pathItems.map(item => (
				<Breadcrumb.Item key={item.path} style={{cursor: "pointer"}}
					onClick={props.onClick.bind(null, item.path)}>
					{item.name}
				</Breadcrumb.Item>
			))}
			{path.length > 0 ? <Breadcrumb.Item>{path[path.length - 1]}</Breadcrumb.Item> : null}
		</Breadcrumb>
	);
}

export default FileBrowser;