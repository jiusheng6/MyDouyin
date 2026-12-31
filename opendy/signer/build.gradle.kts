plugins {
    application
}

repositories {
    mavenCentral()
    maven("https://jitpack.io")
}

dependencies {
    implementation("com.github.zhkl0228.unidbg:unidbg-android:0.9.8")
}

application {
    mainClass.set("com.opendy.signer.SignerServer")
}

java {
    toolchain {
        languageVersion.set(JavaLanguageVersion.of(21))
    }
}
