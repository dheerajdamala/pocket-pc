package com.pocketpc.app.wol

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

object WakeOnLan {
    suspend fun sendMagicPacket(
        macAddress: String,
        broadcastIp: String = "255.255.255.255",
        port: Int = 9
    ): Result<Unit> = withContext(Dispatchers.IO) {
        try {
            val clean = macAddress.trim().replace(":", "").replace("-", "").replace(".", "")
            require(clean.length == 12) { "MAC address must be 12 hex digits (e.g. AA:BB:CC:DD:EE:FF)" }
            val macBytes = ByteArray(6) { i ->
                clean.substring(i * 2, i * 2 + 2).toInt(16).toByte()
            }

            val packetBytes = ByteArray(6 + 16 * 6)
            for (i in 0 until 6) packetBytes[i] = 0xFF.toByte()
            for (i in 0 until 16) System.arraycopy(macBytes, 0, packetBytes, 6 + i * 6, 6)

            val address = InetAddress.getByName(broadcastIp)
            val packet = DatagramPacket(packetBytes, packetBytes.size, address, port)
            DatagramSocket().use { socket ->
                socket.broadcast = true
                socket.send(packet)
            }
            Result.success(Unit)
        } catch (e: Exception) {
            Result.failure(e)
        }
    }
}
