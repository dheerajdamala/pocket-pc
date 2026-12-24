package com.pocketpc.app

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.unit.IntSize
import com.pocketpc.app.crypto.IdentityManager
import com.pocketpc.app.files.DriveItem
import com.pocketpc.app.files.RemoteFileEntry
import com.pocketpc.app.files.TransferTask
import com.pocketpc.app.files.formatByteSize
import com.pocketpc.app.pairing.PairingProtocol
import com.pocketpc.app.pairing.QRPayload
import com.pocketpc.app.signaling.SignalingClient
import com.pocketpc.app.ui.mapTouchToNormalized
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.charset.StandardCharsets
import java.security.SecureRandom
import java.util.Base64

class CryptoAndPairingTest {

    @Test
    fun identitySignAndVerifyRoundTrip() {
        val id = IdentityManager.generateIdentity()
        assertTrue(id.deviceId.isNotBlank())

        val msg = "pocketpc-test-message".toByteArray(StandardCharsets.UTF_8)
        val sig = IdentityManager.sign(id.privateKeyB64, msg)

        assertTrue(IdentityManager.verify(id.publicKeyB64, msg, sig))
        assertFalse(IdentityManager.verify(id.publicKeyB64, "tampered".toByteArray(), sig))
    }

    @Test
    fun qrParsingAndPairRequestFlow() {
        val agentId = IdentityManager.generateIdentity()
        val clientId = IdentityManager.generateIdentity()

        val secret = ByteArray(32).also { SecureRandom().nextBytes(it) }
        val secretB64 = Base64.getUrlEncoder().withoutPadding().encodeToString(secret)

        val qrJson = JSONObject().apply {
            put("v", 1)
            put("pairing_id", "pair-123")
            put("pairing_secret", secretB64)
            put("agent_id", agentId.deviceId)
            put("agent_name", "Workstation-X1")
            put("agent_pub_key", agentId.publicKeyB64)
            put("signaling_url", "wss://signal.example.org/ws")
            put("expires_at", 1900000000L)
        }.toString()

        val qr = QRPayload.parse(qrJson)
        assertEquals("Workstation-X1", qr.agentName)

        val req = PairingProtocol.buildPairRequest(qr, clientId, "Pixel 9")
        assertEquals(clientId.deviceId, req.getString("device_id"))
        assertEquals("pair-123", req.getString("pairing_id"))

        val ts = 1735000000L
        val ackMsg = "pocketpc-pair-ack-v1|pair-123|${agentId.deviceId}|$ts".toByteArray(StandardCharsets.UTF_8)
        val ack = JSONObject().apply {
            put("pairing_id", "pair-123")
            put("agent_id", agentId.deviceId)
            put("timestamp", ts)
            put("signature", IdentityManager.sign(agentId.privateKeyB64, ackMsg))
        }

        assertTrue(PairingProtocol.verifyPairAck(ack, agentId.publicKeyB64, "pair-123"))
        assertFalse(PairingProtocol.verifyPairAck(ack, clientId.publicKeyB64, "pair-123"))
    }

    @Test
    fun signedSessionOfferVerification() {
        val agentId = IdentityManager.generateIdentity()
        val sigClient = SignalingClient(agentId, "TestLaptop") {}
        val signed = sigClient.buildSignedSessionPayload("sess-1", "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\n", "offer")
        assertTrue(sigClient.verifySignedSessionPayload(signed, agentId.publicKeyB64))

        val tampered = JSONObject(signed.toString()).put("sdp", "v=0\r\ntampered\r\n")
        assertFalse(sigClient.verifySignedSessionPayload(tampered, agentId.publicKeyB64))
    }

    @Test
    fun touchToNormalizedCoordinateMapping() {
        // 1920x1080 video inside 1920x1080 view at 1x scale -> exact center
        val (cx, cy) = mapTouchToNormalized(
            touch = Offset(960f, 540f),
            viewSize = IntSize(1920, 1080),
            videoWidth = 1920,
            videoHeight = 1080,
            scale = 1f,
            pan = Offset.Zero
        )
        assertEquals(0.5, cx, 0.001)
        assertEquals(0.5, cy, 0.001)
    }

    @Test
    fun fileModelsAndTransferProgress() {
        val drive = DriveItem.fromJson(
            JSONObject("""{"letter":"C","path":"C:\\","label":"OS","drive_type":"fixed","total_bytes":1000,"free_bytes":400,"accessible":true}""")
        )
        assertEquals("C", drive.letter)
        assertTrue(drive.accessible)

        val entry = RemoteFileEntry.fromJson(
            JSONObject("""{"name":"report.pdf","path":"C:\\Users\\test\\report.pdf","is_dir":false,"size":2048,"extension":"pdf","modified":1735000000,"hidden":false}""")
        )
        assertEquals("report.pdf", entry.name)
        assertEquals("2.0 KB", formatByteSize(entry.size))

        val task = TransferTask("t1", "video.mp4", "download", 500L, 1000L, "active")
        assertEquals(0.5f, task.progress, 0.001f)
    }
}
