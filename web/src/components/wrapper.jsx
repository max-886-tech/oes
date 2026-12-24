import React from 'react';
import ProLayout, {PageContainer} from '@ant-design/pro-layout';
import en from 'antd/lib/locale/en_US';
import {ConfigProvider} from "antd";
import './wrapper.css';

function wrapper(props) {
	return (
		<ProLayout
			loading={false}
			title='oes'
			logo={null}
			layout='top'
			navTheme='light'
			collapsed={true}
			fixedHeader={true}
			contentWidth='fluid'
			collapsedButtonRender={Title}
		>
			<PageContainer>
				<ConfigProvider locale={en}>
					{props.children}
				</ConfigProvider>
			</PageContainer>
		</ProLayout>
	);
}

function Title() {
	return (
		<div
			style={{
				userSelect: 'none',
				fontWeight: 500
			}}
		>
			oes
		</div>
	)
}


export default wrapper;
