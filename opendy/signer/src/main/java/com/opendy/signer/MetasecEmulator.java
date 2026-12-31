package com.opendy.signer;

import com.github.unidbg.Emulator;
import com.github.unidbg.Module;
import com.github.unidbg.arm.backend.Backend;
import com.github.unidbg.file.linux.AndroidFileIO;
import com.github.unidbg.linux.ARM64SyscallHandler;
import com.github.unidbg.linux.android.AndroidARM64Emulator;
import com.github.unidbg.linux.file.NetLinkSocket;
import com.github.unidbg.memory.SvcMemory;
import com.github.unidbg.pointer.UnidbgPointer;
import com.github.unidbg.unix.UnixSyscallHandler;
import com.sun.jna.Pointer;
import unicorn.Arm64Const;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Collections;

/** An arm64 emulator with the syscall behaviour libmetasec_ml.so depends on. */
final class MetasecEmulator extends AndroidARM64Emulator {
    private Syscalls syscalls;

    MetasecEmulator(String processName) {
        super(processName, null, Collections.emptyList());
    }

    void setModule(Module module) {
        syscalls.module = module;
    }

    @Override
    protected UnixSyscallHandler<AndroidFileIO> createSyscallHandler(SvcMemory memory) {
        return syscalls = new Syscalls(memory);
    }

    private static final class Syscalls extends ARM64SyscallHandler {
        private static final int NR_SOCKET = 198, NR_TGKILL = 131, AF_NETLINK = 16;
        private static final int FUTEX_WAIT = 0, FUTEX_CMD_MASK = 0x7f, ETIMEDOUT = 110;

        Module module;

        Syscalls(SvcMemory memory) {
            super(memory);
        }

        @Override
        public void hook(Backend backend, int intno, int swi, Object user) {
            Emulator<?> emulator = (Emulator<?>) user;
            int nr = backend.reg_read(Arm64Const.UC_ARM64_REG_X8).intValue();
            long x0 = backend.reg_read(Arm64Const.UC_ARM64_REG_X0).longValue();
            if (Metasec.TRACE && nr == NR_TGKILL) {
                System.out.println("[tgkill] sig=" + backend.reg_read(Arm64Const.UC_ARM64_REG_X2)
                        + " lr=" + emulator.getContext().getLRPointer() + " pc=" + emulator.getContext().getPCPointer());
            }
            if (nr == NR_TGKILL && backend.reg_read(Arm64Const.UC_ARM64_REG_X2).intValue() == 64) {
                backend.reg_write(Arm64Const.UC_ARM64_REG_X0, 0);
                return;
            }
            super.hook(backend, intno, swi, user);
            if (nr == NR_SOCKET && x0 == AF_NETLINK) {
                int fd = backend.reg_read(Arm64Const.UC_ARM64_REG_X0).intValue();
                if (fdMap.get(fd) instanceof NetLinkSocket) fdMap.put(fd, new EmptyNetLinkSocket(emulator));
            }
        }

        /** unidbg throws on waits shorter than 1 ms, which kills the thread; the kernel times out. */
        @Override
        protected int futex(Emulator<?> emulator) {
            Backend backend = emulator.getBackend();
            int cmd = backend.reg_read(Arm64Const.UC_ARM64_REG_X1).intValue() & FUTEX_CMD_MASK;
            Pointer word = UnidbgPointer.register(emulator, Arm64Const.UC_ARM64_REG_X0);
            Pointer timeout = UnidbgPointer.register(emulator, Arm64Const.UC_ARM64_REG_X3);
            int expected = backend.reg_read(Arm64Const.UC_ARM64_REG_X2).intValue();
            if (cmd == FUTEX_WAIT && timeout != null && word.getInt(0) == expected
                    && timeout.getLong(0) == 0 && timeout.getLong(8) < 1_000_000) {
                return -ETIMEDOUT;
            }
            return super.futex(emulator);
        }
    }

    /** Answers every netlink request unidbg does not implement with an empty dump. */
    private static final class EmptyNetLinkSocket extends NetLinkSocket {
        private int sequence;
        private boolean pending;

        EmptyNetLinkSocket(Emulator<?> emulator) {
            super(emulator);
        }

        @Override
        public int write(byte[] data) {
            if (data.length >= 16) sequence = ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN).getInt(8);
            pending = true;
            return super.write(data);
        }

        @Override
        protected int handleType(Pointer buffer, int count, short type) {
            try {
                return super.handleType(buffer, count, type);
            } catch (UnsupportedOperationException e) {
                if (!pending || count < 20) return 0;
                pending = false;
                byte[] done = ByteBuffer.allocate(20).order(ByteOrder.LITTLE_ENDIAN)
                        .putInt(20).putShort((short) 3 /* NLMSG_DONE */).putShort((short) 2 /* NLM_F_MULTI */)
                        .putInt(sequence).array();
                buffer.write(0, done, 0, done.length);
                return done.length;
            }
        }
    }
}
