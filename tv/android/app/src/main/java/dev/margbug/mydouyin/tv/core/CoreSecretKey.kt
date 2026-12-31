package dev.margbug.mydouyin.tv.core

import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import androidx.annotation.RequiresApi
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.BadPaddingException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Wraps a key with one that does not leave the device's keystore. */
internal interface KeyWrap {
    fun wrap(key: ByteArray): ByteArray

    /** Null once the key that wrapped it is gone for good; throws when the keystore only fails now. */
    fun unwrap(wrapped: ByteArray): ByteArray?
}

/**
 * The key the core seals its login files with (#1743), in base64 as [CoreStartConfig] carries it: random, made once,
 * and kept in the app's preferences wrapped by the Android Keystore. Empty leaves the files as they are, in the app's
 * private storage: on Android 5, which has no such keystore, and on a box whose keystore does not work.
 */
internal object CoreSecretKey {
    private const val TAG = "CoreSecretKey"
    private const val PREF = "loginKey"
    private const val SIZE = 32

    fun get(context: Context): String {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return ""
        return get(context.getSharedPreferences("core", Context.MODE_PRIVATE), KeystoreWrap())
    }

    fun get(prefs: SharedPreferences, keys: KeyWrap): String = runCatching {
        val saved = prefs.getString(PREF, null)?.let { Base64.decode(it, Base64.NO_WRAP) }
        val key = saved?.let(keys::unwrap) ?: ByteArray(SIZE).also { fresh ->
            SecureRandom().nextBytes(fresh)
            // On disk before anything is sealed with it.
            check(prefs.edit().putString(PREF, Base64.encodeToString(keys.wrap(fresh), Base64.NO_WRAP)).commit())
        }
        Base64.encodeToString(key, Base64.NO_WRAP)
    }.onFailure { Log.w(TAG, "login files stay unencrypted", it) }.getOrDefault("")
}

@RequiresApi(Build.VERSION_CODES.M)
private class KeystoreWrap : KeyWrap {
    // Loaded on use, inside [CoreSecretKey.get]'s catch.
    private val store by lazy { KeyStore.getInstance(PROVIDER).apply { load(null) } }

    override fun wrap(key: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORM).apply { init(Cipher.ENCRYPT_MODE, generate()) }
        return cipher.iv + cipher.doFinal(key)
    }

    override fun unwrap(wrapped: ByteArray): ByteArray? = try {
        (store.getKey(ALIAS, null) as? SecretKey)?.let { master ->
            val cipher = Cipher.getInstance(TRANSFORM)
            cipher.init(Cipher.DECRYPT_MODE, master, GCMParameterSpec(TAG_BITS, wrapped, 0, IV_BYTES))
            cipher.doFinal(wrapped, IV_BYTES, wrapped.size - IV_BYTES)
        }
    } catch (_: KeyPermanentlyInvalidatedException) { // other InvalidKeyExceptions may be a busy keystore
        null
    } catch (_: BadPaddingException) {
        null
    }

    private fun generate(): SecretKey = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER).run {
        init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        generateKey()
    }

    private companion object {
        const val PROVIDER = "AndroidKeyStore"
        const val ALIAS = "mydouyin-login-key"
        const val TRANSFORM = "AES/GCM/NoPadding"
        const val IV_BYTES = 12
        const val TAG_BITS = 128
    }
}
