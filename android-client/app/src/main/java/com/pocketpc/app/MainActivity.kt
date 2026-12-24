package com.pocketpc.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.lifecycle.viewmodel.compose.viewModel
import com.pocketpc.app.ui.MainViewModel
import com.pocketpc.app.ui.PocketPCApp
import com.pocketpc.app.ui.theme.PocketPCTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            PocketPCTheme {
                val vm: MainViewModel = viewModel()
                PocketPCApp(vm)
            }
        }
    }
}
