package com.pocketpc.app

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.lifecycle.viewmodel.compose.viewModel
import com.pocketpc.app.ui.MainViewModel
import com.pocketpc.app.ui.NavTab
import com.pocketpc.app.ui.PocketPCApp
import com.pocketpc.app.ui.theme.PocketPCTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val sharedUri: Uri? = if (intent?.action == Intent.ACTION_SEND) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
            } else {
                @Suppress("DEPRECATION")
                intent.getParcelableExtra(Intent.EXTRA_STREAM)
            }
        } else null

        setContent {
            PocketPCTheme {
                val vm: MainViewModel = viewModel()
                if (sharedUri != null) {
                    androidx.compose.runtime.LaunchedEffect(sharedUri) {
                        vm.selectTab(NavTab.FILES)
                        vm.filesUploadUris(listOf(sharedUri))
                    }
                }
                PocketPCApp(vm)
            }
        }
    }
}
