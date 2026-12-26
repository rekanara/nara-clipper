// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { RouterProvider } from "@tanstack/react-router"
import { QueryClientProvider } from "@tanstack/react-query"

import "@app/ui/globals.css"
import "./styles/theme.css"
import { router } from "./router.tsx"
import { queryClient } from "@/lib/query-client"
import { AuthProvider, useAuth } from "@/lib/auth-context"
import { setupAppWindow } from "@/lib/app-window"
import { ThemeProvider } from "@/components/theme-provider.tsx"

setupAppWindow()

function AppRouter() {
  const auth = useAuth()
  return <RouterProvider router={router} context={{ auth }} />
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <ThemeProvider>
          <AppRouter />
        </ThemeProvider>
      </AuthProvider>
    </QueryClientProvider>
  </StrictMode>
)
