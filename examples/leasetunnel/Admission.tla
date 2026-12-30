---- MODULE Admission ----
EXTENDS GoData, Integers

OnlyCurrentLease ==
    [][\A l \in GoObjects("lease") :
        goHeap'[l]["connections"] > goHeap[l]["connections"] =>
            goHeap[goRoot]["current"] = l]_goData
====
