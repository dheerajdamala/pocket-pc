package com.pocketpc.app.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val PocketPCDarkColors = darkColorScheme(
    primary = Color(0xFF4F9CF9),
    onPrimary = Color(0xFF061529),
    primaryContainer = Color(0xFF17365D),
    onPrimaryContainer = Color(0xFFD6E7FF),
    secondary = Color(0xFF38BDF8),
    onSecondary = Color(0xFF062030),
    background = Color(0xFF080C12),
    surface = Color(0xFF111824),
    surfaceVariant = Color(0xFF192334),
    outline = Color(0xFF26344B),
    onBackground = Color(0xFFE6EDF7),
    onSurface = Color(0xFFE6EDF7),
    onSurfaceVariant = Color(0xFF8EA3BE),
    error = Color(0xFFF87171)
)

@Composable
fun PocketPCTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = PocketPCDarkColors,
        content = content
    )
}
