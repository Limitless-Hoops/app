import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { limitlessUi } from '@lh/ui/vite'
import { settingsSearchIndexPlugin } from './vite-settings-search.ts'
import path from 'path'

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    limitlessUi({ localPath: process.env.LH_UI_PATH }),
    settingsSearchIndexPlugin(),
  ],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
})
