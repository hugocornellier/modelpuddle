// host.cpp: runs the player's build in a process of its own (see difftest.py). It loads the
// shared library named on the command line and, for each line on stdin, calls one extern "C"
// wrapper and prints its result. The process holds only inputs: the original's results are
// computed by the parent after this process has exited.
//
// Request line:  <symbol> <arg>...      arg = i<int32 decimal> or b<hex bytes>
// Response line: <return value, low 32 bits, unsigned decimal> <hex bytes of each b arg>...
#include <dlfcn.h>
#include <unistd.h>

#include <cstdint>
#include <cstdio>
#include <iostream>
#include <map>
#include <sstream>
#include <string>
#include <vector>

using Word = uintptr_t;

static int nibble(char c) {
    return c <= '9' ? c - '0' : (c | 0x20) - 'a' + 10;
}

int main(int argc, char** argv) {
    if (argc != 2) {
        std::fprintf(stderr, "usage: host <library>\n");
        return 2;
    }
    // Results go to a private copy of stdout; anything the player's code prints goes to stderr.
    FILE* res = fdopen(dup(1), "w");
    dup2(2, 1);
    if (!res) return 6;
    void* lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
    if (!lib) {
        std::fprintf(stderr, "host: %s\n", dlerror());
        return 3;
    }
    std::ios::sync_with_stdio(false);
    std::map<std::string, void*> syms;
    std::string line;
    while (std::getline(std::cin, line)) {
        std::istringstream in(line);
        std::string sym, tok;
        in >> sym;
        void*& fp = syms[sym];
        if (!fp && !(fp = dlsym(lib, sym.c_str()))) {
            std::fprintf(stderr, "host: no symbol %s\n", sym.c_str());
            return 4;
        }
        // Integer and pointer arguments travel in the same registers on the hosts we build for
        // (x86-64 System V, AArch64), so each one is passed as a full word.
        std::vector<Word> args;
        std::vector<std::vector<uint8_t>> bufs;
        std::vector<size_t> buf_arg;
        while (in >> tok) {
            if (tok[0] == 'i') {
                args.push_back((Word)(intptr_t)(int32_t)std::stol(tok.substr(1)));
            } else {
                std::vector<uint8_t> b((tok.size() - 1) / 2);
                for (size_t k = 0; k < b.size(); k++) b[k] = (uint8_t)(nibble(tok[1 + 2 * k]) << 4 | nibble(tok[2 + 2 * k]));
                bufs.push_back(std::move(b));
                buf_arg.push_back(args.size());
                args.push_back(0);
            }
        }
        if (args.size() > 6) {
            std::fprintf(stderr, "host: %s has more than 6 arguments\n", sym.c_str());
            return 5;
        }
        for (size_t k = 0; k < bufs.size(); k++) args[buf_arg[k]] = (Word)bufs[k].data();
        Word a[6] = {0, 0, 0, 0, 0, 0};
        for (size_t k = 0; k < args.size(); k++) a[k] = args[k];
        auto fn = (Word (*)(Word, Word, Word, Word, Word, Word))fp;
        uint32_t r = (uint32_t)fn(a[0], a[1], a[2], a[3], a[4], a[5]);
        std::fprintf(res, "%u", (unsigned)r);
        for (auto& b : bufs) {
            std::fputc(' ', res);
            if (b.empty()) std::fputc('-', res);
            for (uint8_t v : b) std::fprintf(res, "%02x", v);
        }
        std::fputc('\n', res);
    }
    return std::fclose(res) == 0 ? 0 : 7;
}
