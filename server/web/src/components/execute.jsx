import React, { useState } from 'react';

import {
	ModalForm,
	ProFormText
} from '@ant-design/pro-form';

import {
	message,
	Space
} from 'antd';

import {
	CodeOutlined
} from '@ant-design/icons';

import i18n from "../../locale/locale";

const commandStyles = `

	.command-modal .ant-modal-content {
		background: #0c0c0c;
		border: 1px solid #333333;
		border-radius: 8px;
		overflow: hidden;
	}

	.command-modal .ant-modal-header {
		background: #202020;
		border-bottom: 1px solid #333333;
		padding: 14px 18px;
	}

	.command-modal .ant-modal-title {
		color: #f1f1f1;
		font-size: 14px;
		font-weight: 500;
	}

	.command-modal .ant-modal-close {
		color: #a1a1aa;
	}

	.command-modal .ant-modal-close:hover {
		color: #ffffff;
	}

	.command-modal .ant-modal-body {
		background: #0c0c0c;
		padding: 20px;
	}

	.command-modal .ant-modal-footer {
		background: #151515;
		border-top: 1px solid #333333;
		padding: 12px 18px;
	}

	.command-modal .ant-form-item-label > label {
		color: #a1a1aa;
		font-size: 12px;
		font-weight: 500;
	}

	.command-modal .ant-input,
	.command-modal .ant-input-affix-wrapper {
		min-height: 42px;
		background: #111111;
		color: #e5e5e5;
		border: 1px solid #383838;
		border-radius: 5px;
		font-family: Consolas, monospace;
		font-size: 14px;
		box-shadow: none;
	}

	.command-modal .ant-input-affix-wrapper .ant-input {
		min-height: unset;
		border: none;
		background: transparent;
	}

	.command-modal .ant-input:hover,
	.command-modal .ant-input:focus,
	.command-modal .ant-input-affix-wrapper:hover,
	.command-modal .ant-input-affix-wrapper-focused {
		border-color: #60a5fa;
	}

	.command-modal .ant-input-prefix {
		color: #4ade80;
		margin-right: 10px;
		font-family: Consolas, monospace;
		font-weight: 600;
	}

	.command-modal .ant-input::placeholder {
		color: #64748b;
	}

	.command-modal .ant-btn-primary {
		min-height: 35px;
		padding: 0 20px;
		border-radius: 5px;
	}

	.command-description {
		padding-top: 12px;
		margin-top: 8px;
		border-top: 1px solid #333333;
		color: #94a3b8;
		font-size: 11px;
		font-family: Consolas, monospace;
	}

	.command-header {
		display: inline-flex;
		align-items: center;
		gap: 8px;
	}

	@media (max-width: 640px) {

		.command-modal .ant-modal-body {
			padding: 12px;
		}

		.command-modal .ant-form-item {
			margin-bottom: 16px;
		}
	}
`;

function Execute(props) {

	const {
		onSubmit,
		onCancel,
		onVisibleChange,
		modalProps,
		...modalFormProps
	} = props;

	const [submitting, setSubmitting] = useState(false);

	const configured = typeof onSubmit === 'function';

	async function onFinish(form) {

		if (!configured) {

			message.warning(
				'No authorized submission handler configured'
			);

			return false;
		}

		if (!form.cmd || !form.cmd.trim()) {

			message.warning('Enter a command');

			return false;
		}

		setSubmitting(true);

		try {

			const result = await onSubmit({
				cmd: form.cmd.trim(),
				args: form.args || ''
			});

			return result === true;

		} catch (error) {

			console.error(error);

			message.error('Submission failed');

			return false;

		} finally {

			setSubmitting(false);
		}
	}

	return (

		<ModalForm

			{...modalFormProps}

			modalProps={{

				destroyOnClose: true,
				maskClosable: false,

				...modalProps,

				className: [
					'command-modal',
					modalProps?.className
				].filter(Boolean).join(' ')

			}}

			title={

				<Space className="command-header">

					<CodeOutlined />

					<span>Command Prompt</span>

				</Space>

			}

			width={720}

			onFinish={onFinish}

			onVisibleChange={open => {

				if (typeof onVisibleChange === 'function') {
					onVisibleChange(open);
				}

				if (!open && typeof onCancel === 'function') {
					onCancel();
				}
			}}

			submitter={{

				searchConfig: {
					submitText: 'Execute'
				},

				submitButtonProps: {
					loading: submitting,
					disabled: !configured,
					icon: <CodeOutlined />
				},

				render: (_, elems) => elems.slice(-1)

			}}

		>

			<style>{commandStyles}</style>

			<ProFormText

				name="cmd"

				label={i18n.t('EXECUTE.CMD_PLACEHOLDER')}

				placeholder="Enter command"

				fieldProps={{

					prefix: 'C:\\>',

					autoComplete: 'off',

					spellCheck: false,

					disabled: submitting

				}}

				rules={[{

					required: true,

					whitespace: true,

					message: 'Please enter a command'

				}]}

			/>

			<ProFormText

				name="args"

				label={i18n.t('EXECUTE.ARGS_PLACEHOLDER')}

				placeholder="Enter optional arguments"

				fieldProps={{

					autoComplete: 'off',

					spellCheck: false,

					disabled: submitting

				}}

			/>

			<div className="command-description">

				{configured
					? 'Command submission mode'
					: 'No submission handler configured'}

			</div>

		</ModalForm>
	);
}

export default Execute;