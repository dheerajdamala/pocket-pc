package com.pocketpc.app.pairing

import com.pocketpc.app.crypto.DeviceIdentity
import com.pocketpc.app.crypto.IdentityManager
import org.json.JSONObject
import java.nio.charset.StandardCharsets
import java.util.Base64

data class QRPayload(
    val version: Int,
    val pairingId: String,
    val pairingSecret: String,
    val agentId: String,
    val agentName: String,
    val agentPubKey: String,
    val signalingUrl: String,
    val expiresAt: Long
) {
    companion object {
        fun parse(rawJson: String): QRPayload {
            val obj = JSONObject(rawJson)
            return QRPayload(
                version = obj.optInt("v", 1),
                pairingId = obj.getString("pairing_id"),
                pairingSecret = obj.getString("pairing_secret"),
                agentId = obj.getString("agent_id"),
                agentName = obj.optString("agent_name", "Windows PC"),
                agentPubKey = obj.getString("agent_pub_key"),
                signalingUrl = obj.getString("signaling_url"),
                expiresAt = obj.getLong("expires_at")
            )
        }
    }
}

object PairingProtocol {
    fun buildPairRequest(
        qr: QRPayload,
        identity: DeviceIdentity,
        deviceName: String,
        timestampSec: Long = System.currentTimeMillis() / 1000L,
        nonce: String = IdentityManager.randomNonce()
    ): JSONObject {
        val secretBytes = Base64.getUrlDecoder().decode(qr.pairingSecret)
        val canonical = "${qr.pairingId}|${identity.deviceId}|$timestampSec|$nonce"
        val hmacProof = IdentityManager.hmacSha256(
            secretBytes,
            canonical.toByteArray(StandardCharsets.UTF_8)
        )
        val signMsg = "pocketpc-pair-v1|$canonical".toByteArray(StandardCharsets.UTF_8)
        val signature = IdentityManager.sign(identity.privateKeyB64, signMsg)

        return JSONObject().apply {
            put("pairing_id", qr.pairingId)
            put("device_id", identity.deviceId)
            put("device_name", deviceName)
            put("public_key", identity.publicKeyB64)
            put("timestamp", timestampSec)
            put("nonce", nonce)
            put("hmac_proof", hmacProof)
            put("signature", signature)
        }
    }

    fun verifyPairAck(ack: JSONObject, expectedAgentPubKey: String, expectedPairingId: String): Boolean {
        val pairingId = ack.optString("pairing_id")
        val agentId = ack.optString("agent_id")
        val ts = ack.optLong("timestamp", 0L)
        val sig = ack.optString("signature")
        if (pairingId != expectedPairingId || agentId.isEmpty() || sig.isEmpty()) return false

        val msg = "pocketpc-pair-ack-v1|$pairingId|$agentId|$ts".toByteArray(StandardCharsets.UTF_8)
        return IdentityManager.verify(expectedAgentPubKey, msg, sig)
    }
}
