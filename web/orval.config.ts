import { defineConfig } from 'orval'

// Generates web/src/api/mes.ts from the spec swag writes (make swagger).
export default defineConfig({
  mes: {
    input: '../docs/swagger/swagger.json',
    output: {
      target: 'src/api/mes.ts',
      client: 'fetch',
      mode: 'single',
      baseUrl: '',
    },
  },
})
