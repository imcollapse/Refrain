const { defineConfig } = require("@playwright/test");

module.exports = defineConfig({
  testDir: "./tests",
  use: {
    baseURL: "http://127.0.0.1:3333",
    launchOptions: { executablePath: process.env.CHROMIUM_PATH }
  },
  webServer: {
    command: "sh tests/preview.sh",
    url: "http://127.0.0.1:3333/config"
  }
});
