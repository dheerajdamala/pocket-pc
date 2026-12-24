package com.pocketpc.app.crypto

import org.bouncycastle.crypto.generators.Ed25519KeyPairGenerator
import org.bouncycastle.crypto.params.Ed25519KeyGenerationParameters
import org.bouncycastle.crypto.params.Ed25519PrivateKeyParameters
import org.bouncycastle.crypto.params.Ed25519PublicKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

data class DeviceIdentity(
    val deviceId: String,
    val publicKeyB64: String,
    val privateKeyB64: String
)

object IdentityManager {
    private val rng = SecureRandom()

    fun generateIdentity(): DeviceIdentity {
        val gen = Ed25519KeyPairGenerator()
        gen.init(Ed25519KeyGenerationParameters(rng))
        val pair = gen.generateKeyPair()
        val pub = (pair.public as Ed25519PublicKeyParameters).encoded
        val priv = (pair.private as Ed25519PrivateKeyParameters).encoded

        return DeviceIdentity(
            deviceId = deriveDeviceId(pub),
            publicKeyB64 = Base64.getEncoder().encodeToString(pub),
            privateKeyB64 = Base64.getEncoder().encodeToString(priv)
        )
    }

    fun deriveDeviceId(rawPublicKey: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(rawPublicKey)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(digest)
    }

    fun sign(privateKeyB64: String, message: ByteArray): String {
        val privBytes = Base64.getDecoder().decode(privateKeyB64)
        val privParams = Ed25519PrivateKeyParameters(privBytes, 0)
        val signer = Ed25519Signer()
        signer.init(true, privParams)
        signer.update(message, 0, message.size)
        return Base64.getEncoder().encodeToString(signer.generateSignature())
    }

    fun verify(publicKeyB64: String, message: ByteArray, signatureB64: String): Boolean {
        return try {
            val pubBytes = Base64.getDecoder().decode(publicKeyB64)
            val sigBytes = Base64.getDecoder().decode(signatureB64)
            val pubParams = Ed25519PublicKeyParameters(pubBytes, 0)
            val verifier = Ed25519Signer()
            verifier.init(false, pubParams)
            verifier.update(message, 0, message.size)
            verifier.verifySignature(sigBytes)
        } catch (_: Exception) {
            false
        }
    }

    fun hmacSha256(secret: ByteArray, message: ByteArray): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(secret, "HmacSHA256"))
        return Base64.getEncoder().encodeToString(mac.doFinal(message))
    }

    fun randomNonce(bytes: Int = 16): String {
        val buf = ByteArray(bytes)
        rng.nextBytes(buf)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(buf)
    }
}
