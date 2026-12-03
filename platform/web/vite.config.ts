import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import path from 'node:path'

function yulangVersionManifest(version: string, builtAt: string): Plugin {
  return {
    name: 'yulang-version-manifest',
    configureServer(server) {
      server.middlewares.use('/version.json', (_req, res) => {
        res.setHeader('Content-Type', 'application/json; charset=utf-8')
        res.setHeader('Cache-Control', 'no-store')
        res.end(JSON.stringify({ version: 'dev', built_at: builtAt }))
      })
    },
    generateBundle() {
      this.emitFile({
        type: 'asset',
        fileName: 'version.json',
        source: `${JSON.stringify({ version, built_at: builtAt }, null, 2)}\n`,
      })
      this.emitFile({
        type: 'asset',
        fileName: '.gitkeep',
        source: '',
      })
    },
  }
}

export default defineConfig(({ command }) => {
  const builtAt = new Date().toISOString()
  const buildVersion = command === 'serve' ? 'dev' : Date.now().toString(36)

  return {
    plugins: [vue(), yulangVersionManifest(buildVersion, builtAt)],
    define: {
      __APP_BUILD_VERSION__: JSON.stringify(buildVersion),
    },
    resolve: {
      alias: {
        '@': path.resolve(__dirname, 'src'),
      },
    },
    server: {
      port: 5173,
      proxy: {
        '/api/v1/ws': {
          target: 'http://127.0.0.1:18080',
          ws: true,
          changeOrigin: true,
        },
        '/api': {
          target: 'http://127.0.0.1:18080',
          changeOrigin: true,
        },
        '/docs': {
          target: 'http://127.0.0.1:18080',
          changeOrigin: true,
        },
        '/openapi.yaml': {
          target: 'http://127.0.0.1:18080',
          changeOrigin: true,
        },
      },
    },
    build: {
      outDir: path.resolve(__dirname, '../internal/webui/dist'),
      emptyOutDir: true,
      chunkSizeWarningLimit: 1500,
    },
  }
})
