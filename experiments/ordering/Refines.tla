---- MODULE Refines ----
EXTENDS model
Contract == INSTANCE Ack WITH committed <- closed["main_channel_1"],
                              acknowledged <- closed["main_channel_2"]
ImplementsAck == Contract!Spec
====
