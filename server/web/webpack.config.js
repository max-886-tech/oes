const path = require("path");
const esbuild = require("esbuild");
const HtmlWebpackPlugin = require("html-webpack-plugin");
const CopyWebpackPlugin = require("copy-webpack-plugin");
const { ESBuildMinifyPlugin } = require("esbuild-loader");
const { CleanWebpackPlugin } = require("clean-webpack-plugin");
const AntdDayjsWebpackPlugin = require("antd-dayjs-webpack-plugin");
const CompressionPlugin = require("compression-webpack-plugin");

module.exports = (env, args) => {
    const mode = (args && args.mode) || "production";
    const isDev = mode === "development";

    return {
        mode,
        entry: path.join(__dirname, "src/index.jsx"),
        output: {
            publicPath: isDev ? undefined : "./",
            path: path.resolve(__dirname, "dist"),
            filename: "[name].[contenthash:7].js",
            clean: true, // webpack 5 native; CleanWebpackPlugin kept below is harmless
        },
        devtool: isDev ? "eval-source-map" : false,
        module: {
            rules: [
                {
                    test: /\.(js|jsx)$/i,
                    loader: "esbuild-loader",
                    include: path.resolve(__dirname, "src"), // covers src/explorer, src/locale, src/terminal now
                    options: {
                        loader: "jsx",
                        target: "es2015",
                    },
                },
                {
                    test: /\.css$/,
                    use: [
                        "style-loader",
                        "css-loader",
                        {
                            loader: "esbuild-loader",
                            options: { loader: "css", minify: true },
                        },
                    ],
                },
                {
                    test: /\.less$/,
                    use: [
                        "style-loader",
                        "css-loader",
                        {
                            loader: "less-loader",
                            options: { lessOptions: { javascriptEnabled: true } },
                        },
                    ],
                },
            ],
        },
        resolve: {
            extensions: [".js", ".jsx"],
            alias: {
                "@": path.resolve(__dirname, "src"),
                "@explorer": path.resolve(__dirname, "src/explorer"),
                "@locale": path.resolve(__dirname, "src/locale"),
                "@terminal": path.resolve(__dirname, "src/terminal"),
            },
            modules: [path.resolve(__dirname, "src"), "node_modules"],
        },
        plugins: [
            new HtmlWebpackPlugin({
                appMountId: "root",
                template: path.resolve(__dirname, "public/index.html"),
                filename: "index.html",
                inject: true,
            }),
            new CleanWebpackPlugin(),
            new AntdDayjsWebpackPlugin(),
            new CopyWebpackPlugin({
                patterns: [
                    { from: path.resolve(__dirname, "public/ace.js") },
                    { from: path.resolve(__dirname, "public/ext-modelist.js") },
                ],
            }),
            new CompressionPlugin({
                test: /\.(js|css|html)$/,
                // FIX: v10 placeholder is [path][base], not [file].
                // Produces <asset>.gz next to the asset, e.g. /main.abc.js.gz —
                // exactly what serveGzip() opens in main.go.
                filename: "[path][base].gz",
                algorithm: "gzip",
                threshold: 128 * 1024,
                minRatio: 0.8,
                compressionOptions: { level: 9 },
            }),
        ],
        optimization: {
            minimize: !isDev,
            minimizer: [
                new ESBuildMinifyPlugin({
                    css: true,
                    target: "es2015",
                    implementation: esbuild,
                    legalComments: "none",
                }),
            ],
            runtimeChunk: "single",
            splitChunks: isDev
                ? false
                : {
                      chunks: "all",
                      filename: "[name].chunk.[contenthash:7].js",
                      cacheGroups: {
                          react: {
                              test: /react|redux|react-router/i,
                              priority: -1,
                              reuseExistingChunk: true,
                          },
                          common: {
                              test: /axios|i18next|dayjs/i,
                              priority: -2,
                              reuseExistingChunk: true,
                          },
                          proForm: {
                              test: /pro-form/i,
                              priority: -3,
                              reuseExistingChunk: true,
                          },
                          proTable: {
                              test: /pro-table/i,
                              priority: -3,
                              reuseExistingChunk: true,
                          },
                          proLayout: {
                              test: /pro-layout/i,
                              priority: -3,
                              reuseExistingChunk: true,
                          },
                          antd: {
                              test: /antd|ant-design/i,
                              priority: -4,
                              reuseExistingChunk: true,
                          },
                          ace: {
                              test: /react-ace|ace-builds/i,
                              priority: -5,
                              reuseExistingChunk: true,
                          },
                          xterm: {
                              test: /xterm/i,
                              priority: -6,
                              reuseExistingChunk: true,
                          },
                          vendor: {
                              test: /[\\/]node_modules[\\/]/i,
                              priority: -7,
                              reuseExistingChunk: true,
                          },
                      },
                  },
        },
        devServer: {
            port: 3000,
            open: true,
            hot: true,
            // Single proxy: ws:true handles desktop/terminal upgrades;
            // note target is 8001 — run server with `-listen :8001`
            // or change to 8000 to match default.
            proxy: {
                "/api": {
                    target: "http://localhost:8001",
                    ws: true,
                    secure: false,
                    changeOrigin: true,
                },
            },
        },
    };
};